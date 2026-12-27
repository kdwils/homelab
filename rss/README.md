# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 04a9f73ca6172c9e28fdf392ff2c976215205d3f
helm template rss . --namespace rss --values ./apps/rss/environments/homelab/homelab.yaml --include-crds
```
