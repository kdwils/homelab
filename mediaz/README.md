# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 6a15420feeddfa050024c93b634fa9104a14c666
helm template mediaz . --namespace media --values ./media/mediaz/environments/homelab/homelab.yaml --include-crds
```
