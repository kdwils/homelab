# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 6a5d5fde6a40f94a8fc1d61ea4ceb31b889a0630
helm template mediaz . --namespace media --values ./media/mediaz/environments/homelab/homelab.yaml --include-crds
```
