# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 7bd1ff973b19b92049ddf7c12f4f46184e02a511
helm template renovate . --namespace renovate --values ./infra/renovate/environments/homelab/homelab.yaml --include-crds
```
