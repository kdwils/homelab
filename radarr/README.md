# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 9a5fc65ba72b882822d1ecc003e43275e1b3519b
helm template radarr . --namespace media --values ./media/radarr/environments/homelab/homelab.yaml --include-crds
```
