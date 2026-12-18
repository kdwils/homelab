# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 87f64c5a1b99945c14b897e16e0ac352d12ee760
helm template blog . --namespace blog --values ./apps/blog/environments/dev/homelab.yaml --include-crds
```
