# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout fe06c82dbc5e61851e4e79dab97c815bcd8b7c99
helm template pocketid . --namespace pocketid --values ./apps/pocketid/environments/homelab/homelab.yaml --include-crds
```
