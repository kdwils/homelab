# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 165fd42f7eada170fba4c0a46d078d30b8b97ea1
helm template plex . --namespace media --values ./media/plex/environments/homelab/homelab.yaml --include-crds
```
