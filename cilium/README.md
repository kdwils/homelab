# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 630f2d96e0a2364bfd3f6284346a79d341ee2214
helm template cilium . --namespace kube-system --values ./infra/cilium/environments/homelab/homelab.yaml --include-crds
```
