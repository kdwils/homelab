# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout a75e80937beed12f7b0b82aa0dc925a79957c06c
helm template transmission . --namespace media --values ./media/transmission/environments/homelab/homelab.yaml --include-crds
```
