# AGENTS.md

This file provides guidance to AI agents when working with code in this repository.

## Repository Overview

This is a GitOps-managed homelab Kubernetes cluster (k3s) using ArgoCD for continuous deployment, the ArgoCD source hydrator plus GitOps Promoter for rendered manifests, and Renovate for dependency updates. Applications are organized into four ArgoCD projects: **infra** (infrastructure), **apps** (personal projects), **media** (*arr stack), and **monitoring** (observability).

Source-of-truth Helm values live on `main`. The ArgoCD source hydrator renders them into plain Kubernetes manifests and pushes them to per-app `environments/<app>-next` branches. GitOps Promoter opens a PR from each `-next` branch to `environments/<app>`, which is merged by hand, and ArgoCD syncs `environments/<app>`. Simple Kustomize apps (Pattern B) are not hydrated yet and sync directly from `main`.

## Essential Commands

### Cluster Interaction
```bash
# View cluster resources
kubectl get applications -n argocd
kubectl get appprojects -n argocd
kubectl -n promoter-system get promotionstrategy  # one per hydrated app

# Sync an ArgoCD application manually
kubectl patch app <app-name> -n argocd -p '{"operation":{"initiatedBy":{"username":"admin"},"sync":{"revision":"HEAD"}}}' --type merge

# Check hydration and promotion
kubectl -n argocd get app <app> -o jsonpath='{.status.sourceHydrator}'
kubectl -n promoter-system get promotionstrategy <app>
git ls-remote --heads origin 'environments/*-next'
```

### Local Development
```bash
# Validate Kubernetes manifests
kubectl apply --dry-run=client -f <file>

# Build manifests with Kustomize
kustomize build <directory>

# Validate Helm chart
helm template <release-name> <chart-path> -f <values-file>

# Create/update sealed secrets
kubeseal --controller-name=sealed-secrets --controller-namespace=kube-system -o yaml < secret.yaml > sealedsecret.yaml

# Regenerate the network/platform diagram (source of truth is the YAML, not the HTML/SVG)
cd docs/diagrams && python3 generate_diagrams.py && python3 export_svgs.py
```

## Architecture

### GitOps Workflow

1. **Parent Application** (`projects/parent-app.yaml`) - Bootstrap application that manages everything
2. **Top-level Kustomization** (`kustomization.yaml`) - References all project application directories
3. **ArgoCD Projects** (`projects/*.yaml`) - Define project boundaries and permissions
4. **ArgoCD Applications** (`*/applications/*.yaml`) - Use `sourceHydrator` to render a chart on `main` (Pattern A and A2), or point to Kustomize directories on `main` (Pattern B)

### Hydration and Promotion

Each Helm-rendered app is an ArgoCD Application with `spec.sourceHydrator`:

```yaml
sourceHydrator:
  drySource:
    repoURL: https://github.com/kdwils/homelab
    path: charts/homelab            # or charts/<component> for Pattern A2
    targetRevision: main
    helm:
      releaseName: <app>
      valueFiles:
        - ../../apps/<app>/environments/homelab/homelab.yaml
  syncSource:
    targetBranch: environments/<app>
    path: <app>
  hydrateTo:
    targetBranch: environments/<app>-next
```

**Flow**:
```
Change merged to main (values, chart, or Renovate bump) ->
ArgoCD hydrator renders it to environments/<app>-next ->
GitOps Promoter opens a PR environments/<app>-next -> environments/<app> ->
manual review and merge (autoMerge: false) -> ArgoCD syncs environments/<app>
```

- GitOps Promoter is configured in `infra/gitops-promoter/environments/homelab/homelab.yaml`. Every hydrated app must be listed under `promotion.apps`, otherwise no PR is opened. Remove an app from that list when you remove the app, or its PromotionStrategy sits at `Ready=False`.
- Review the Promoter PR diff carefully: it is the rendered manifest change that reaches the cluster.
- Helm dependencies are not committed. The hydrator rebuilds them from `Chart.lock` (`charts/*/charts/*.tgz` is gitignored). The one exception is `charts/sealedsecrets`, whose upstream chart repo is gone, so its archive stays committed.
- Do not edit `environments/*` branches by hand.

### Application Patterns

**Pattern A: Consolidated `homelab-chart` (most apps and media)**

The majority of apps use the shared `homelab-chart` via a single consolidated meta-chart at `charts/homelab`. The meta-chart declares each app as a dependency with an alias:

```yaml
# charts/homelab/Chart.yaml snippet
dependencies:
  - name: homelab-chart
    version: ^0.1.0
    repository: oci://ghcr.io/kdwils/charts
    alias: radarr
```

Directory layout:
```
apps/<app>/
  environments/
    homelab/
      homelab.yaml       # values under the alias key (e.g. "radarr:")
    # some apps have multiple environments, e.g. blog/dev and blog/prod

media/<app>/
  environments/
    homelab/
      homelab.yaml       # values under the alias key
```

ArgoCD Application: `sourceHydrator` with `drySource.path: charts/homelab` and `valueFiles` pointing at the app's `homelab.yaml` (see Hydration and Promotion). `main` only ever holds the source values; rendered manifests live on the `environments/*` branches.

Apps using this pattern include: blog, bluesky, baldsky, mealie, pocketid, rss, vaultwarden, events, and most media apps (radarr, sonarr, bazarr, prowlarr, byparr, flaresolverr, plex, transmission, mediaz).

**Pattern A2: Third-party chart wrapper** (`charts/<component>/`)

Used for upstream infrastructure components that have their own Helm chart. The wrapper chart depends on both the upstream chart (aliased to the component name) and `homelab-chart` (aliased `homelab`) for HTTPRoute/SecurityPolicy extras.

```
charts/<component>/
  Chart.yaml                 # upstream chart + homelab-chart dependency
  charts/                    # cached .tgz dependencies
<project>/<component>/
  environments/homelab/
    homelab.yaml             # values for both the upstream chart and homelab-chart
```

Examples: argocd, cert-manager, cloudflared, cnpg, coder, crowdsec, envoy-gateway, envoy-proxy-bouncer, kube-prometheus-stack, longhorn, nats, sealedsecrets, seerr, tailscale, vpa.

**Pattern B: Simple Kustomize**

Direct Kubernetes manifests with a `kustomization.yaml`. ArgoCD points to the directory on `main` (`targetRevision: HEAD`). Renovate manages image updates.

Examples: `apps/excalidraw/`, `apps/hoarder/`.

### Cluster Networking (CNI)

The CNI is **Cilium** (tunnel vxlan, `kubeProxyReplacement: true`), migrated from k3s's embedded flannel. Cilium also replaces kube-proxy: k3s runs with `disable-kube-proxy: true` and there are no `KUBE-SVC` iptables rules, so **Cilium is the only thing translating Service IPs**. MetalLB and kube-vip are unchanged. Values live in `infra/cilium/environments/homelab/homelab.yaml` (hydrated through the `cilium` Application).

- k3s servers run with `flannel-backend: none` and `disable-network-policy: true` in `/etc/rancher/k3s/config.yaml`. Do not remove these.
- With flannel off, containerd uses its default CNI dirs: conf `/etc/cni/net.d`, bin `/opt/cni/bin` (not the `/var/lib/rancher/k3s/...` dirs).
- Cilium needs the API server at `k8sServiceHost` (the kube-vip VIP). Rollback and execution notes: `docs/plans/flannel-to-cilium-agent-runbook.md`.
- `socketLB.hostNamespaceOnly: true` is required. With socket LB active in pod namespaces, Cilium only translates a ClusterIP when a process in the pod calls `connect()`/`sendmsg()`. Packets a pod merely *forwards* (the Tailscale operator proxies DNAT tailnet traffic to a Service ClusterIP) were never translated, hit the host stack as an untranslated VIP, and were dropped because kube-proxy is gone. Symptom: `dig @<tailnet IP>` hangs while an in-cluster `dig` to the same ClusterIP works. Hubble shows `<svc>:53 (world) to-stack FORWARDED` instead of `to-endpoint`. Do not remove this setting. Upstream documents it: https://tailscale.com/kb/1236/kubernetes-operator#cilium-in-kube-proxy-replacement-mode (socket LB in pod namespaces bypasses the proxy's netfilter rules); see also https://github.com/tailscale/tailscale/issues/14149#issuecomment-2771235682. The Helm key is `socketLB.hostNamespaceOnly` (ConfigMap `bpf-lb-sock-hostns-only`); `socketLB-host-namespace-only` is not read by Cilium. Related runbook: `docs/plans/kube-proxy-removal-runbook.md`.

### Tailscale (operator, ACLs, DNS)

The Tailscale operator (`infra/tailscale/`) creates a proxy pod (`ts-<svc>-*` in the `tailscale` namespace) for each Service with `loadBalancerClass: tailscale`. ACLs live outside this repo in `github.com/kdwils/tailscale-acls` (`policy.hujson`). Pushes to its `main` apply the ACL via GitHub Actions using the `TS_API_KEY` secret, which **expires** (a 401 `API token invalid` in the run means it needs regenerating; a failed run means the ACL change is NOT live).

- Proxies get `tag:k8s` by default (`PROXY_TAGS`). Override per Service with the annotation `tailscale.com/tags: "tag:xxx"`. Every tag you use must be listed in `tagOwners` with `tag:k8s-operator` as owner, or the operator cannot assign it. Apply the ACL change before the cluster change.
- ACLs are port scoped. `tag:vps` and `tag:mgnx-vps` may only reach `tag:homelab-gateway:443/8443`. Anyone (`*`) may reach `tag:dns:53`. `tailscale ping` succeeding does not prove a port is allowed, because disco pings bypass ACLs.
- Blocky's tailnet exposure is the `blocky-tailscale` extraService (`infra/blocky/environments/homelab/homelab.yaml`), tagged `tag:dns`, tailnet IP `100.126.199.55` (`dns-blocky-tailscale.tail18ac2.ts.net`). The Plex VPS (`oracle-vps`, tag `tag:vps`) resolves DNS through it. If the VPS cannot resolve names (even `dnf` fails), check in order: the proxy's tag matches an ACL rule; `kubectl -n dns logs deploy/blocky` shows queries from the proxy pod IP; Hubble shows `to-endpoint` and not `to-stack` for the proxy's traffic (see Cluster Networking).

### Infrastructure Components (Critical Deployment Order)

1. **SealedSecrets** - Encrypts secrets in git, decrypts in cluster
2. **ArgoCD** - GitOps controller
3. **Cert-Manager** - TLS certificate management
4. **Envoy Gateway** - Gateway API ingress controller, terminates TLS
5. **Storage** - NFS provisioner, Longhorn

All managed as ArgoCD applications with automated sync.

### Secrets Management

Secrets use the SealedSecrets operator:
- Encrypted with `kubeseal` before committing to git
- Stored as `SealedSecret` resources with `encryptedData`
- Automatically decrypted by the controller in cluster
- Apps reference the decrypted `Secret` via `envFrom.secretRef`

**Common Pattern in Helm Values**:
```yaml
sealedsecrets:
  - name: <app>-secret
    data:
      KEY_NAME: AgAr...  # Encrypted value
```

The `homelab-chart` template creates both the SealedSecret and references it in pods.

### Ingress Pattern

All applications use Envoy Gateway with HTTPRoute resources:

```yaml
httproute:
  create: true
  hostnames:
    - <app>.kyledev.co         # Public
    - <app>.int.kyledev.co     # Internal
    - <app>.ts.kyledev.co      # Tailscale
  parentRefs:
    - name: homelab
      namespace: envoy-gateway-system
```

See `docs/diagrams/` for the full picture of how these hostnames resolve and route into the gateway (Cloudflare Tunnel, the Plex VPS+Caddy exception, Blocky DNS, cert-manager, CrowdSec ext-authz) and how ArgoCD and GitOps Promoter fit around it.

#### Plex routing and DNS

Plex is the exception to the Cloudflare Tunnel pattern. Public `plex.kyledev.co` resolves to Cloudflare, which forwards to a public VPS (Caddy). The VPS reaches the homelab gateway over Tailscale (`ts-homelab-gateway` pod), so Envoy sees the Tailscale proxy pod as the client and the real client IP only via `X-Forwarded-For` (a Cloudflare edge IP).

- **LAN clients must not use that path.** Blocky (`infra/blocky/environments/homelab/homelab.yaml`, `customDNS.mapping`) maps `plex.kyledev.co` to the MetalLB gateway IP `192.168.0.249`. Without it, LAN clients (e.g. the TV) hairpin through Cloudflare -> VPS -> Tailscale, get classified as remote by Plex, and buffer. LAN traffic reaches Envoy SNATed as a node pod-network address (`10.42.x.x`).
- Plex's `LanNetworksBandwidth` must include `192.168.0.0/24,10.42.0.0/16` so those sessions count as local. It is set in Plex's own Preferences, not in this repo.
- Envoy Gateway has a default 15s route request timeout, which truncates long Plex downloads (`/library/parts/.../file.mkv`). `media/plex/environments/homelab/homelab.yaml` sets a `backendTrafficPolicies` entry (`requestTimeout: 0s`) for the `plex-public` route.
- `charts/homelab/templates/backend-traffic-policies.yaml` renders the top-level `backendTrafficPolicies:` list (`name`, `targetRoute`, `timeout`) in any app's values file as an Envoy Gateway `BackendTrafficPolicy`, since the shared homelab-chart does not support it.

### Authentication

Many apps integrate with **PocketID** (self-hosted OIDC provider):
- OIDC configuration URL: `https://pocketid.kyledev.co/.well-known/openid-configuration`
- Client credentials stored as SealedSecrets
- User groups: `friends`, `admins`

Some apps also use **CrowdSec** with an Envoy proxy bouncer for security:
```yaml
securityPolicy:
  extAuth:
    grpc:
      backendRefs:
        - name: homelab-envoy-proxy-bouncer
          namespace: envoy-gateway-system
```

### Dependency Updates

**Renovate** (`renovate.json`, Mend-hosted app):
- Runs Monday before 6am Eastern; majors need approval from the dependency dashboard
- Managers: `helmv3` (`charts/*/Chart.yaml`, with `Chart.lock`) and `helm-values` for images in `*/environments/**/homelab.yaml`
- Kargo's old version constraints are reproduced as `packageRules` (blocky 0.35, bluesky 0.4, cloudflared 2026 calver, cilium 1.20, envoy-gateway 1.x, plex version-only compare)
- `homelab-chart` bumps are one PR and restart every pod on the shared chart (the `helm.sh/chart` label is in every pod template). State that cost in review
- Critical infra and security-critical apps are labelled and never automerged
- events and mediaz (only `sha-*` tags) are not managed yet
- `renovate.json` is validated on PRs by `.github/workflows/renovate-config.yaml`

## Working with Applications

### Adding a New Application

#### Option 1: Consolidated `homelab-chart` Application (Pattern A)

For most apps and media workloads.

1. Add a dependency to `charts/homelab/Chart.yaml`:
```yaml
dependencies:
  - name: homelab-chart
    version: ^0.1.0
    repository: oci://ghcr.io/kdwils/charts
    alias: <app>
```

2. Update `charts/homelab/Chart.lock`:
```bash
cd charts/homelab && helm dependency update   # the .tgz archives are gitignored
```

3. Create values files:
```bash
mkdir -p apps/<app>/environments/homelab   # or media/<app>/environments/homelab
```
Write `homelab.yaml` with values under the alias key (`<app>:`).

4. Create ArgoCD Application (`apps/applications/<app>.yaml` or `media/applications/<app>.yaml`) with a `sourceHydrator` as shown in Hydration and Promotion (copy an existing app such as `rss`).

5. Add the application file to the relevant `applications/kustomization.yaml`.

6. Add the app to `promotion.apps` in `infra/gitops-promoter/environments/homelab/homelab.yaml` (`autoMerge: false`).

7. Commit and open a PR. After it merges, the hydrator renders the app to `environments/<app>-next` and GitOps Promoter opens the promotion PR; merge it to deploy.

#### Option 2: Third-Party Chart Wrapper (Pattern A2)

For infrastructure components with an upstream Helm chart.

1. Create `charts/<component>/Chart.yaml` with the upstream chart and `homelab-chart` aliased as `homelab`.
2. Generate the lock file: `cd charts/<component> && helm dependency update` (commit `Chart.lock`, not the `.tgz`).
3. Create `<project>/<component>/environments/homelab/homelab.yaml` with values.
4. Create ArgoCD Application (`<project>/applications/<component>.yaml`) with `sourceHydrator.drySource.path: charts/<component>`.
5. Add the component to `promotion.apps` in `infra/gitops-promoter/environments/homelab/homelab.yaml`.

#### Option 3: Simple Kustomize Application (Pattern B)

1. Create directory with manifests:
```bash
mkdir apps/<app>   # or infra/, monitoring/, media/
# Add deployment.yaml, service.yaml, httproute.yaml, etc.
```

2. Create `kustomization.yaml`.

3. Create ArgoCD Application (`targetRevision: HEAD`) and add it to that project's `applications/kustomization.yaml`.

### Updating an Application

**Hydrated apps (Patterns A and A2)**:
- Renovate opens PRs against `main` for image and chart bumps; review and merge them
- The hydrator renders the change to `environments/<app>-next` and GitOps Promoter opens a promotion PR
- Review the rendered diff and merge the promotion PR to trigger the ArgoCD sync

**Simple Apps (Pattern B)**:
- Update image tags or manifests directly
- Commit and push to `main` - ArgoCD syncs automatically

### Debugging Application Issues

```bash
# Check ArgoCD sync status
kubectl get app <app> -n argocd -o yaml

# View application logs
kubectl logs -n <namespace> -l app=<app>

# Check hydrator and promotion state
kubectl -n argocd get app <app> -o jsonpath='{.status.sourceHydrator}'
kubectl -n promoter-system describe promotionstrategy <app>

# Check sealed secret decryption
kubectl get secret <secret-name> -n <namespace>
```

## Project Structure

```
/
  projects/                    # ArgoCD AppProjects and parent app
    parent-app.yaml            # Bootstrap application
    apps.yaml / infra.yaml / media.yaml / monitoring.yaml
  apps/                        # Personal projects
    applications/               # ArgoCD Application resources
    <app>/                      # Per-app values (Pattern A) or Kustomize manifests (Pattern B)
      environments/
        homelab/
          homelab.yaml
  infra/                        # Critical infrastructure components
    applications/                # ArgoCD Application resources
    <component>/                 # Values for Pattern A2 components
  media/                        # Media management apps
    applications/
    <app>/
      environments/homelab/
        homelab.yaml
  monitoring/                   # Observability and security
    applications/
    <component>/
      environments/homelab/
        homelab.yaml
  charts/                       # Top-level Pattern A2 chart wrappers + consolidated homelab chart
    homelab/                    # Meta-chart that declares all Pattern A apps as aliases
    <component>/                # One per Pattern A2 component
  docs/diagrams/                # Generated network/platform architecture diagram
  kustomization.yaml            # Top-level orchestration
```

## Shared Helm Chart

Most applications use the `homelab-chart` (https://github.com/kdwils/helm-charts) which provides:
- Standardized Deployment template
- Service creation
- HTTPRoute (Gateway API) ingress
- PersistentVolumeClaim management
- SealedSecret creation
- SecurityPolicy (external auth) support
- VerticalPodAutoscaler support

Pattern A apps consume it through the consolidated `charts/homelab` meta-chart. Pattern A2 apps consume it directly as a chart dependency aliased `homelab`.

**Common Values Structure (Pattern A alias key)**:
```yaml
<app>:
  serviceAccount:
    create: true
  deployment:
    image:
      repository: <image>
      tag: <version>
    env: {}
    envFrom: []
    resources:
      limits: {}
      requests: {}
  service:
    create: true
    port: <port>
  httproute:
    create: true
    hostnames: []
  pvc:
    create: true
    pvcs: []
  sealedsecrets: []
  securityPolicy: {}
  verticalPodAutoscaler:
    enabled: false
```

## Coder Templates

Coder workspace templates and modules can be stored under `apps/coder/templates/` and consumed by the in-cluster Coder deployment. Agent-specific skill instructions for building registry-style templates and modules live outside this repo at `~/.agents/skills/coder-templates/SKILL.md` and `~/.agents/skills/coder-modules/SKILL.md`.

## Important Notes

- All ArgoCD applications use automated sync with prune and self-heal
- Hydrated apps sync from `environments/<app>`, which only GitOps Promoter updates (via the promotion PR). Never push to `environments/*` branches by hand
- Simple Kustomize apps (Pattern B) sync directly from `main`
- Never commit unencrypted secrets - always use `kubeseal`
- Infrastructure apps must remain operational - they are critical dependencies
- When adding or removing a hydrated app, update `promotion.apps` in `infra/gitops-promoter/environments/homelab/homelab.yaml`
- Review Promoter PRs carefully - they are the rendered manifests that reach the cluster
- Do not commit `secrets/`, `secret.yaml`, `values.yaml`, or `.terraform/` directories
