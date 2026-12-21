# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 3bad8ee4cf7d346f0943f22a8fcdfaea38ea310a
helm template vaultwarden . --namespace vaultwarden --values ./apps/vaultwarden/environments/homelab/homelab.yaml --include-crds
```
