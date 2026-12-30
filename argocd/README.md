# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 3d591aa5de98999c2180015cba5f9b108e7c2042
helm template argocd . --namespace argocd --values ./infra/argocd/environments/homelab/homelab.yaml --include-crds
```
