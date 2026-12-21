# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout bae07dfea199e78b29347849919dec24a7bbdca6
helm template transmission . --namespace media --values ./media/transmission/environments/homelab/homelab.yaml --include-crds
```
