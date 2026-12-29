# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 72d2b79bcdbb7c58916ead90aa2c7d0d7d2bf925
helm template kube-prometheus-stack . --namespace monitoring --values ./monitoring/kube-prometheus-stack/environments/homelab/homelab.yaml --include-crds
```
