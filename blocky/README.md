# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 5552078c4fc261614158c8652c874c2e730a0e26
helm template blocky . --namespace dns --values ./infra/blocky/environments/homelab/homelab.yaml --include-crds
```
