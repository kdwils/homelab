# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 8b0525ff5df69332b64f5de3454fbafae8880991
helm template bazarr . --namespace media --values ./media/bazarr/environments/homelab/homelab.yaml --include-crds
```
