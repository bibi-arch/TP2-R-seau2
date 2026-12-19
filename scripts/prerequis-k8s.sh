#!/usr/bin/env bash
# prerequis-k8s.sh — Installation d'Envoy Gateway et de metrics-server.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Installe ce dont le TP a besoin dans le cluster Docker Desktop (une fois) :
#   - Envoy Gateway (la Gateway HTTPS), comme à l'atelier 15;
#   - metrics-server (le HPA lit l'utilisation CPU des pods), comme au cours 17.
set -euo pipefail

kubectl apply --server-side -f https://github.com/envoyproxy/gateway/releases/download/v1.10.0/install.yaml
kubectl wait --timeout=5m -n envoy-gateway-system deployment/envoy-gateway --for=condition=Available

kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
# Cluster local seulement : metrics-server vérifie l'identité des kubelets; sur Docker Desktop,
# cette vérification échoue habituellement, on la désactive (cours 17).
if ! kubectl get deployment metrics-server -n kube-system -o jsonpath='{.spec.template.spec.containers[0].args}' | grep -q kubelet-insecure-tls; then
  kubectl patch deployment metrics-server -n kube-system --type='json' \
    -p='[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
fi
kubectl wait --timeout=3m -n kube-system deployment/metrics-server --for=condition=Available
echo "Envoy Gateway et metrics-server sont prêts."
