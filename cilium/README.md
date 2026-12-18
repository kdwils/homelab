# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 09793a2af1e7508f546216f4455171944b7ddb3d
helm template cilium . --namespace kube-system --values ./infra/cilium/environments/homelab/homelab.yaml --include-crds
```
