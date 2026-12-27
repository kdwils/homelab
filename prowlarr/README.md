# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout 4dd00dc672b0d86f5f98a576247e6eb1f1394922
helm template prowlarr . --namespace media --values ./media/prowlarr/environments/homelab/homelab.yaml --include-crds
```
