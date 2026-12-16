# 71 — Kubernetes Fundamentals (and Local k3d)

## What Problem It Solves
Docker Compose manages containers on one host, but lacks automated health-based replacement, zero-downtime rolling updates, declarative replica scaling, and multi-node scheduling.

## How It Works Internally
Kubernetes continuously reconciles **desired state** (YAML manifests in `etcd`) against **actual state** (running Pods on nodes) via controller loops (`kube-controller-manager`, `kube-scheduler`, `kubelet`).
EventForge uses **`k3d`** (Rancher's lightweight K3s running inside Docker) with an isolated `infra/k8s/.kubeconfig` so you can practice real Kubernetes on a 16 GB laptop without touching any external cluster.

## Where It Lives
- Makefile targets: `make k8s-create`, `make k8s-deploy`, `make k8s-status`, `make k8s-delete`
- Chart: `infra/helm/eventforge/`

## Interview Question
What is the Kubernetes reconciliation loop, and why is declarative state preferred over imperative scripts?
