use serde::{Deserialize, Serialize};
use thiserror::Error;

/// FailureClass matches contracts/errors/failure-classes.json and Go's retry.FailureClass.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum FailureClass {
    Transient,
    Permanent,
    Validation,
    Cancelled,
    Timeout,
    WorkerLost,
}

impl FailureClass {
    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Transient => "transient",
            Self::Permanent => "permanent",
            Self::Validation => "validation",
            Self::Cancelled => "cancelled",
            Self::Timeout => "timeout",
            Self::WorkerLost => "worker_lost",
        }
    }

    pub fn is_retryable(&self) -> bool {
        matches!(self, Self::Transient | Self::Timeout | Self::WorkerLost)
    }
}

#[derive(Debug, Error)]
pub enum HandlerError {
    #[error("{code}: {message}")]
    Classified {
        code: String,
        message: String,
        class: FailureClass,
    },
    #[error("storage error: {0}")]
    Storage(#[from] std::io::Error),
    #[error("invalid payload: {0}")]
    Json(#[from] serde_json::Error),
}

impl HandlerError {
    pub fn validation(code: impl Into<String>, message: impl Into<String>) -> Self {
        Self::Classified {
            code: code.into(),
            message: message.into(),
            class: FailureClass::Validation,
        }
    }

    pub fn permanent(code: impl Into<String>, message: impl Into<String>) -> Self {
        Self::Classified {
            code: code.into(),
            message: message.into(),
            class: FailureClass::Permanent,
        }
    }

    pub fn transient(code: impl Into<String>, message: impl Into<String>) -> Self {
        Self::Classified {
            code: code.into(),
            message: message.into(),
            class: FailureClass::Transient,
        }
    }

    pub fn cancelled(message: impl Into<String>) -> Self {
        Self::Classified {
            code: "CANCELLED".to_string(),
            message: message.into(),
            class: FailureClass::Cancelled,
        }
    }

    pub fn timeout(message: impl Into<String>) -> Self {
        Self::Classified {
            code: "EXECUTION_TIMEOUT".to_string(),
            message: message.into(),
            class: FailureClass::Timeout,
        }
    }

    pub fn code(&self) -> &str {
        match self {
            Self::Classified { code, .. } => code.as_str(),
            Self::Storage(_) => "STORAGE_IO_ERROR",
            Self::Json(_) => "INVALID_PAYLOAD",
        }
    }

    pub fn failure_class(&self) -> FailureClass {
        match self {
            Self::Classified { class, .. } => *class,
            Self::Storage(io_err) => match io_err.kind() {
                std::io::ErrorKind::NotFound => FailureClass::Permanent,
                _ => FailureClass::Transient,
            },
            Self::Json(_) => FailureClass::Validation,
        }
    }
}
