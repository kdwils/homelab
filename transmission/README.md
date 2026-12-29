# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout bece4d4d2cc31334097eb3caa8c0225267981043
helm template transmission . --namespace media --values ./media/transmission/environments/homelab/homelab.yaml --include-crds
```
