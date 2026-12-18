# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 4edd92dacc069021e6521bb0b0237e096db11a76
helm template blog . --namespace blog --values ./apps/blog/environments/dev/homelab.yaml --include-crds
```
