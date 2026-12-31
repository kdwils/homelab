# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout acc4d5eef6d5602c4196ed21c856f587523673ec
helm template argocd . --namespace argocd --values ./infra/argocd/environments/homelab/homelab.yaml --include-crds
```
