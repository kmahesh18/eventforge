use crate::config::WorkerConfig;
use crate::contracts::JobMessage;
use futures_lite::StreamExt;
use lapin::options::{
    BasicAckOptions, BasicConsumeOptions, BasicNackOptions, BasicQosOptions,
    ExchangeDeclareOptions, QueueBindOptions, QueueDeclareOptions,
};
use lapin::types::{AMQPValue, FieldTable, ShortString};
use lapin::{Connection, ConnectionProperties, ExchangeKind};
use std::time::Duration;
use tokio::sync::mpsc;
use tokio::sync::watch;
use tracing::{error, info, warn};

pub struct IncomingDelivery {
    pub message: JobMessage,
    pub queue_name: String,
    pub redelivered: bool,
    pub delivery: lapin::message::Delivery,
}

impl IncomingDelivery {
    pub async fn ack(&self) -> lapin::Result<()> {
        self.delivery.ack(BasicAckOptions::default()).await
    }

    pub async fn nack(&self, requeue: bool) -> lapin::Result<()> {
        self.delivery
            .nack(BasicNackOptions {
                multiple: false,
                requeue,
            })
            .await
    }
}

/// Runs the reconnecting RabbitMQ consumer loop, declaring the shared 12-queue polyglot
/// topology (auto + go + rust across 4 priorities + DLX/DLQ) and subscribing to:
///   - eventforge.jobs.rust.{critical,high,normal,low}
///   - eventforge.jobs.{critical,high,normal,low}
pub async fn run_consumer_loop(
    cfg: WorkerConfig,
    tx: mpsc::Sender<IncomingDelivery>,
    mut shutdown: watch::Receiver<bool>,
) {
    let mut backoff = Duration::from_secs(1);

    loop {
        if *shutdown.borrow() {
            break;
        }

        match connect_and_consume(&cfg, &tx, &mut shutdown).await {
            Ok(()) => {
                info!("rabbitmq consumer stopped cleanly");
                break;
            }
            Err(err) => {
                if *shutdown.borrow() {
                    break;
                }
                error!(error = %err, backoff_secs = backoff.as_secs(), "rabbitmq consumer disconnected; reconnecting");
                tokio::select! {
                    _ = tokio::time::sleep(backoff) => {}
                    _ = shutdown.changed() => {
                        if *shutdown.borrow() {
                            break;
                        }
                    }
                }
                backoff = (backoff * 2).min(Duration::from_secs(15));
            }
        }
    }
}

async fn connect_and_consume(
    cfg: &WorkerConfig,
    tx: &mpsc::Sender<IncomingDelivery>,
    shutdown: &mut watch::Receiver<bool>,
) -> anyhow::Result<()> {
    // lapin treats a bare trailing '/' as empty vhost ""; strip it to use default vhost "/".
    let amqp_url = if cfg.rabbitmq_url.ends_with('/') && !cfg.rabbitmq_url.ends_with("/%2f") {
        cfg.rabbitmq_url.trim_end_matches('/')
    } else {
        cfg.rabbitmq_url.as_str()
    };
    let conn = Connection::connect(amqp_url, ConnectionProperties::default()).await?;
    let channel = conn.create_channel().await?;

    // Declare exchanges (direct exchange matching Go backend topology)
    channel
        .exchange_declare(
            &cfg.rabbitmq_exchange,
            ExchangeKind::Direct,
            ExchangeDeclareOptions {
                durable: true,
                ..Default::default()
            },
            FieldTable::default(),
        )
        .await?;

    channel
        .exchange_declare(
            &cfg.rabbitmq_dlx,
            ExchangeKind::Direct,
            ExchangeDeclareOptions {
                durable: true,
                ..Default::default()
            },
            FieldTable::default(),
        )
        .await?;

    // Declare dead-letter queue
    channel
        .queue_declare(
            &cfg.rabbitmq_dlq,
            QueueDeclareOptions {
                durable: true,
                ..Default::default()
            },
            FieldTable::default(),
        )
        .await?;

    channel
        .queue_bind(
            &cfg.rabbitmq_dlq,
            &cfg.rabbitmq_dlx,
            "jobs.dead_letter",
            QueueBindOptions::default(),
            FieldTable::default(),
        )
        .await?;

    let mut queue_args = FieldTable::default();
    queue_args.insert(
        ShortString::from("x-dead-letter-exchange"),
        AMQPValue::LongString(cfg.rabbitmq_dlx.clone().into()),
    );
    queue_args.insert(
        ShortString::from("x-dead-letter-routing-key"),
        AMQPValue::LongString("jobs.dead_letter".into()),
    );

    let priorities = ["critical", "high", "normal", "low"];
    let mut subscribed_queues: Vec<String> = Vec::with_capacity(8);

    // Declare all 12 queues (auto, go, rust x 4 priorities) so topology is identical
    // regardless of whether Go or Rust boots first.
    for p in priorities {
        // Shared auto lane
        let auto_q = format!("{}.{p}", cfg.rabbitmq_queue_prefix);
        channel
            .queue_declare(
                &auto_q,
                QueueDeclareOptions {
                    durable: true,
                    ..Default::default()
                },
                queue_args.clone(),
            )
            .await?;
        channel
            .queue_bind(
                &auto_q,
                &cfg.rabbitmq_exchange,
                &format!("jobs.dispatch.{p}"),
                QueueBindOptions::default(),
                FieldTable::default(),
            )
            .await?;
        if p == "normal" {
            let _ = channel
                .queue_bind(
                    &auto_q,
                    &cfg.rabbitmq_exchange,
                    "jobs.dispatch",
                    QueueBindOptions::default(),
                    FieldTable::default(),
                )
                .await;
        }

        // Go-only lane
        let go_q = format!("{}.go.{p}", cfg.rabbitmq_queue_prefix);
        channel
            .queue_declare(
                &go_q,
                QueueDeclareOptions {
                    durable: true,
                    ..Default::default()
                },
                queue_args.clone(),
            )
            .await?;
        channel
            .queue_bind(
                &go_q,
                &cfg.rabbitmq_exchange,
                &format!("jobs.dispatch.go.{p}"),
                QueueBindOptions::default(),
                FieldTable::default(),
            )
            .await?;

        // Rust-only lane
        let rust_q = format!("{}.rust.{p}", cfg.rabbitmq_queue_prefix);
        channel
            .queue_declare(
                &rust_q,
                QueueDeclareOptions {
                    durable: true,
                    ..Default::default()
                },
                queue_args.clone(),
            )
            .await?;
        channel
            .queue_bind(
                &rust_q,
                &cfg.rabbitmq_exchange,
                &format!("jobs.dispatch.rust.{p}"),
                QueueBindOptions::default(),
                FieldTable::default(),
            )
            .await?;

        // Rust worker subscribes to rust-dedicated first, then shared auto lane.
        subscribed_queues.push(rust_q);
        subscribed_queues.push(auto_q);
    }

    // Channel-wide QoS prefetch prevents priority inversion and bounds memory.
    channel
        .basic_qos(cfg.prefetch, BasicQosOptions { global: false })
        .await?;

    info!(
        worker_id = %cfg.worker_id,
        prefetch = cfg.prefetch,
        queues = ?subscribed_queues,
        "rust worker connected to rabbitmq"
    );

    // Spawn a lightweight forwarder task per subscribed queue, feeding the bounded mpsc channel.
    let (err_tx, mut err_rx) = mpsc::channel::<anyhow::Error>(8);
    let mut handles = Vec::new();

    for q_name in subscribed_queues {
        let mut consumer = channel
            .basic_consume(
                &q_name,
                &format!("{}-{}", cfg.worker_id, q_name),
                BasicConsumeOptions {
                    no_ack: false,
                    ..Default::default()
                },
                FieldTable::default(),
            )
            .await?;

        let tx_clone = tx.clone();
        let err_tx_clone = err_tx.clone();
        let mut sd = shutdown.clone();
        let q_label = q_name.clone();

        handles.push(tokio::spawn(async move {
            loop {
                tokio::select! {
                    biased;
                    _ = sd.changed() => {
                        if *sd.borrow() {
                            break;
                        }
                    }
                    next = consumer.next() => {
                        match next {
                            Some(Ok(delivery)) => {
                                match serde_json::from_slice::<JobMessage>(&delivery.data) {
                                    Ok(msg) => {
                                        let redelivered = delivery.redelivered;
                                        let incoming = IncomingDelivery {
                                            message: msg,
                                            queue_name: q_label.clone(),
                                            redelivered,
                                            delivery,
                                        };
                                        if tx_clone.send(incoming).await.is_err() {
                                            break;
                                        }
                                    }
                                    Err(parse_err) => {
                                        warn!(queue = %q_label, error = %parse_err, "poison message; nacking without requeue to DLX");
                                        let _ = delivery.nack(BasicNackOptions { multiple: false, requeue: false }).await;
                                    }
                                }
                            }
                            Some(Err(e)) => {
                                let _ = err_tx_clone.send(e.into()).await;
                                break;
                            }
                            None => {
                                let _ = err_tx_clone.send(anyhow::anyhow!("consumer stream closed for {q_label}")).await;
                                break;
                            }
                        }
                    }
                }
            }
        }));
    }

    tokio::select! {
        _ = shutdown.changed() => {
            for h in handles {
                h.abort();
            }
            let _ = conn.close(200, "graceful shutdown").await;
            Ok(())
        }
        Some(err) = err_rx.recv() => {
            for h in handles {
                h.abort();
            }
            Err(err)
        }
    }
}
