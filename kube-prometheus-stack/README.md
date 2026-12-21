# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 8afb95074d729cd2e8149bcd0c591ee8bcb0ac62
helm template kube-prometheus-stack . --namespace monitoring --values ./monitoring/kube-prometheus-stack/environments/homelab/homelab.yaml --include-crds
```
