# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 3474aa45bd6b3cd8be94e6f1c807d6c7240b0d58
helm template blog . --namespace blog --values ./apps/blog/environments/dev/homelab.yaml --include-crds
```
