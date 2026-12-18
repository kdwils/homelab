# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 735c70ed94b73de389dad7fde8d6f96cdd3261c1
helm template kube-prometheus-stack . --namespace monitoring --values ./monitoring/kube-prometheus-stack/environments/homelab/homelab.yaml --include-crds
```
