# Manifest Hydration

To hydrate the manifests in this repository, run the following commands:

```shell
git clone https://github.com/kdwils/homelab
# cd into the cloned directory
git checkout dfc6b93435af8ec4debce31782ffae8f50c50972
helm template prowlarr . --namespace media --values ./media/prowlarr/environments/homelab/homelab.yaml --include-crds
```
