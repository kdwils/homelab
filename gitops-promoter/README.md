# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout ce9584f5f11bd74c41630ec183d1abdfc5b4cab2
helm template gitops-promoter . --namespace promoter-system --values ./infra/gitops-promoter/environments/homelab/homelab.yaml --include-crds
```
