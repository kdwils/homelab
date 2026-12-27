# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 0ac4f3fb81849e8c256611f91166419ebea405e9
helm template headlamp . --namespace headlamp --values ./infra/headlamp/environments/homelab/homelab.yaml --include-crds
```
