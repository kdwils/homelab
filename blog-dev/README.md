# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 1761c16d1a63cfbf20410e284cfeac15e4bcdafa
helm template blog . --namespace blog --values ./apps/blog/environments/dev/homelab.yaml --include-crds
```
