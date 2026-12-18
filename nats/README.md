# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 3077d73e8d53aa02af30a66f8f1372753c2129c4
helm template nats . --namespace nats --values ./apps/nats/environments/homelab/nats.yaml --include-crds
```
