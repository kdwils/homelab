# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout a8e4fe08d4ebdc9027c2e8c80d6e9c523202e86b
helm template pocketid . --namespace pocketid --values ./apps/pocketid/environments/homelab/homelab.yaml --include-crds
```
