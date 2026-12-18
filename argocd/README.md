# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout b00d3841d02c37b8185b71a85c3c52df16ddfab0
helm template argocd . --namespace argocd --values ./infra/argocd/environments/homelab/homelab.yaml --include-crds
```
