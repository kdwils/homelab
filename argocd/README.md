# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout a87be04acd168f4bbeeb44570367529273bed6a4
helm template argocd . --namespace argocd --values ./infra/argocd/environments/homelab/homelab.yaml --include-crds
```
