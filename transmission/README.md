# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 00c86274863fd90a455e5e7b99b31c2e627106df
helm template transmission . --namespace media --values ./media/transmission/environments/homelab/homelab.yaml --include-crds
```
