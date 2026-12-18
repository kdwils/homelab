# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 6d89cf47003545f668434fc82c4839832c57ec93
helm template cert-manager . --namespace cert-manager --values ./infra/cert-manager/environments/homelab/homelab.yaml --include-crds
```
