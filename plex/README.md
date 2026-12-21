# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 7fc9907d1bad181201d669f766f5d8fa8443974d
helm template plex . --namespace media --values ./media/plex/environments/homelab/homelab.yaml --include-crds
```
