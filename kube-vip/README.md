# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 950e3feb9be79e3ea20396127d3b74e476ea2227
helm template kube-vip . --namespace kube-system --values ./infra/kube-vip/environments/homelab/homelab.yaml --include-crds
```
