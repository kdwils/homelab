# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 26784274cbf108a56fc11e831c24188ba5ab96b8
helm template pocketid . --namespace pocketid --values ./apps/pocketid/environments/homelab/homelab.yaml --include-crds
```
