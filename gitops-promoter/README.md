# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout a4c8947ae764205d9e426c72e4de33c4aca09b31
helm template gitops-promoter . --namespace promoter-system --values ./infra/gitops-promoter/environments/homelab/homelab.yaml --include-crds
```
