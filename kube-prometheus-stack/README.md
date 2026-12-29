# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 68fa75ebd4c9cfe4c5f83c7ca7d5d0edd71755e5
helm template kube-prometheus-stack . --namespace monitoring --values ./monitoring/kube-prometheus-stack/environments/homelab/homelab.yaml --include-crds
```
