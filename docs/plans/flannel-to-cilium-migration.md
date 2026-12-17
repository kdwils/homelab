# Plan: migrate k3s CNI from flannel to Cilium

Status: draft. Nothing applied. Written from read-only inspection of the cluster on 2026-12.

## 0. Current state (observed)

| Item | Value |
|---|---|
| Nodes | `m1,m2,m3` control-plane+etcd (Pi, arm64, Ubuntu 26.04, kernel 7.0 raspi, NIC `eth0`); `w1,w2` workers (amd64, Ubuntu 24.04, kernel 6.8, NIC `enp1s0` on w1) |
| CNI | k3s embedded flannel, `vxlan`, port 8472, VNI 1 (`flannel.1`, `cni0` on every node) |
| Pod CIDR | `10.42.0.0/16`, one /24 per node (m1=.0, m2=.1, m3=.2, w1=.3, w2=.4) |
| kube-proxy | k3s built-in (iptables) |
| API VIP | kube-vip (hostNetwork), `192.168.0.20`, ARP |
| LoadBalancer | MetalLB L2, pool `192.168.0.21/32`, `.230-.250` (Envoy gateway = `.249`, Blocky has `externalTrafficPolicy: Local`) |
| k3s server config | `/etc/rancher/k3s/config.yaml` on m1: `cluster-init`, `node-ip`, `tls-san`, `disable: traefik, servicelb, gateway-api-crd`, OIDC/audit apiserver args. No `flannel-backend` or `disable-network-policy` set. |
| Worker join | w1 agent uses `--server https://100.123.171.8:6443` (a **Tailscale** IP, not the VIP) |
| Network policy | none in repo, no CiliumNetworkPolicy CRDs |
| Hostnetwork components that survive a CNI outage | kube-vip, MetalLB speaker, node-exporter, alloy, k3s itself |
| Sensitive workloads | Longhorn (2 workers only), CNPG, NATS (3 replicas on w1/w2), Tailscale operator + `ts-*` proxies, CrowdSec, Blocky (LAN DNS) |
| Repo layout | Pattern A2 wrapper charts in `charts/<x>`, values in `infra/<x>/environments/homelab/homelab.yaml`, Application in `infra/applications/<x>.yaml`, rendered via Kargo `render-homelab` (hydrator migration in progress, see `source-hydrator-migration.md`) |

## 1. Decisions (make these before starting)

1. **Cutover style: planned full outage (~30-60 min), not live per-node migration.** k3s's embedded flannel is a cluster-wide server setting, so the Cilium "per-node CiliumNodeConfig" live migration does not fit cleanly. The cluster is small and the outage is simple to reason about and roll back.
2. **Keep the pod CIDR `10.42.0.0/16`** and use `ipam.mode: kubernetes` (Cilium uses each node's existing `spec.podCIDR`). No re-IPing, same rollback path.
3. **Phase 1 is CNI only.** `kubeProxyReplacement: false`, keep MetalLB for LB IPs, keep kube-vip. Do kube-proxy replacement, Cilium L2 announcements, Hubble, and policy as separate follow-ups (section 6). This keeps blast radius small.
4. **Datapath:** VXLAN tunnel (same as today), `tunnelPort: 8472` is free once flannel is gone. Native routing is a later option (nodes are all on `192.168.0.0/24`).
5. **Pin the `devices`** so Cilium never attaches to `tailscale0`: `devices: "eth0 enp+"` (verify w2's NIC name first).
6. **Version:** pick a current Cilium stable and pin it in the wrapper chart. The same values file is used for bootstrap and GitOps so the handoff is a zero diff.

## 2. Pre-flight (no downtime)

### 2.1 Facts to verify
- [ ] Config on `m2`, `m3`, and agent flags on `w2`: `ssh m2@m2 cat /etc/rancher/k3s/config.yaml` etc. Confirm all three servers share the same relevant settings (m1 has `cluster-init`; others should have `server:`/token).
- [ ] NIC names: `ssh w2@w2 ip -br link`.
- [ ] Kernel BPF support on Pi kernel: `zcat /proc/config.gz | grep -E 'CONFIG_BPF=|CONFIG_BPF_SYSCALL|CONFIG_NET_CLS_BPF|CONFIG_BPF_JIT|CONFIG_NET_SCH_INGRESS|CONFIG_CGROUPS|CONFIG_CRYPTO_USER_API_HASH'` (or `/boot/config-$(uname -r)`). Cilium needs these built in or as modules; run `cilium-dbg`/`cilium install` precheck later.
- [ ] `/sys/fs/bpf` mounted on each node (`mount | grep bpf`; Cilium mounts it if not).
- [ ] Why w1 joins via Tailscale `100.123.171.8`: decide if the agents should be moved to `https://192.168.0.20:6443` (the kube-vip VIP) as part of this window. Recommended: yes, it removes a dependency on Tailscale (which itself runs in pods that die during the outage). Requires `192.168.0.20` in `tls-san` (it already is).
- [ ] Is Blocky the LAN's only DNS? If so, DNS is down for the whole window. Set a secondary DNS on the router/DHCP (or do the work at a quiet time).

### 2.2 Backups
- [ ] etcd snapshot on each server: `sudo k3s etcd-snapshot save --name pre-cilium-$(hostname)`; copy off-node (`/var/lib/rancher/k3s/server/db/snapshots`).
- [ ] CNPG: take a fresh backup / confirm last base backup + WAL archiving is healthy.
- [ ] Longhorn: confirm recent backups/snapshots of important volumes; all volumes healthy (no rebuilding) before starting.
- [ ] Save current state for rollback: `kubectl get nodes -o yaml > nodes.yaml`, copy each node's `/etc/rancher/k3s/config.yaml`, `/etc/systemd/system/k3s*.service*`.
- [ ] Record flannel leftovers to clean: `flannel.1`, `cni0`, `/var/lib/rancher/k3s/agent/etc/cni/net.d/10-flannel.conflist`, `/run/flannel`.

### 2.3 Repo prep (merge to `main` *before* the window, but do not enable sync yet)
Open a PR with:
- `charts/cilium/Chart.yaml`: wrapper (Pattern A2), dependency `cilium` (repo `https://helm.cilium.io`, pinned version). Run `helm dependency update`, commit `Chart.lock`/`.tgz` per repo convention.
- `infra/cilium/environments/homelab/homelab.yaml`: the **single** values file used for both bootstrap and GitOps (see 5.1).
- `infra/applications/cilium.yaml` (project `infra`, destination ns `kube-system`) **not yet** listed in `infra/applications/kustomization.yaml`. It is added in Phase 3 so Argo does not race the manual install.
- Kargo/render wiring (`apps/kargo/resources/projects/cilium.yaml`, `render-homelab` step) or hydrator config, matching whichever flow `infra/*` apps use at that time.
- Chart rendering must pass `--include-crds` (Cilium ships CRDs in `crds/`, hydrator does, old Kargo `helm-template` step did not) so check which path applies.

### 2.4 Staging
- Pre-pull images on all nodes to avoid registry dependence during the outage (agent, operator, `certgen` if used): `ssh <n> sudo k3s ctr images pull quay.io/cilium/cilium:<ver>` (arm64 and amd64 manifests are multi-arch). The `cilium` CLI and `helm` on the laptop.
- Decide the Argo CD handling: before the window, set the `parent` app and `infra` apps to not auto-prune (or pause `argocd-applicationset`/Kargo auto-promotion) so nothing is mutated while nodes are NotReady.

## 3. Phase 1: spin down

Goal: no pods running on flannel, no flannel state on any node, API still reachable via the kube-vip VIP.

1. **Announce / quiet period.** Pause Kargo auto-promotion (`autoPromotionEnabled`) and merge freeze.
2. **Scale down stateful workloads cleanly** (so volumes detach and data is consistent):
   - CNPG: hibernate clusters (`cnpg.io/hibernation=on` annotation) or scale down.
   - NATS, any app with RWO PVCs that are write-heavy: scale to 0.
   - Longhorn: leave the system pods; just make sure volumes are detached after workloads stop (`kubectl -n longhorn-system get volumes.longhorn.io`).
3. **Cordon all nodes.** `kubectl cordon m1 m2 m3 w1 w2`. Do not drain control planes fully; static/hostNetwork pods keep running and the rest is going to be killed anyway.
4. **Stop workers first** (w2, then w1):
   ```bash
   ssh w2@w2 'sudo systemctl stop k3s-agent && sudo k3s-killall.sh'
   ```
   `k3s-killall.sh` stops containers, removes `cni0`/`flannel.1`, flushes iptables. Verify: `ip -br link | grep -E 'flannel|cni0'` is empty.
5. **Edit server config on all three control planes while still running** (nothing reads it until restart). Add to `/etc/rancher/k3s/config.yaml`:
   ```yaml
   flannel-backend: none
   disable-network-policy: true
   # Phase 1 keeps kube-proxy. Add `disable-kube-proxy: true` only in the later KPR phase.
   ```
   Keep `cluster-cidr` default (`10.42.0.0/16`) unchanged. Do not touch `service-cidr`.
6. **Roll the control planes one at a time, keeping etcd quorum (2 of 3):** for each of `m3`, `m2`, then `m1` (the `cluster-init` node last):
   ```bash
   ssh mX@mX 'sudo systemctl stop k3s && sudo k3s-killall.sh'
   ssh mX@mX 'sudo rm -f /var/lib/rancher/k3s/agent/etc/cni/net.d/10-flannel.conflist; sudo ip link delete flannel.1 2>/dev/null; sudo ip link delete cni0 2>/dev/null'
   ssh mX@mX 'sudo systemctl start k3s'
   ```
   Wait for `kubectl get --raw /readyz` via the VIP and `etcdctl`/`kubectl get nodes` to show the node registered before moving on. Nodes will be `NotReady` (no CNI config). That is expected.
   - kube-vip is a hostNetwork DaemonSet on control planes (`node-role.kubernetes.io/control-plane=true`); verify `192.168.0.20:6443` stays reachable (it may flap one lease period, 5s, during each restart).
7. **Reboot every node once** (recommended, one at a time for control planes) to clear residual iptables/conntrack/netns state: `sudo reboot`. Skip rebooting a CP until the previous one is back.
8. **Do not start the worker agents yet** (start after Cilium is installed so they join straight onto Cilium). If moving workers to the VIP: edit `K3S_URL`/`--server` in `/etc/systemd/system/k3s-agent.service` (or `/etc/systemd/system/k3s-agent.service.env`) to `https://192.168.0.20:6443`, then `sudo systemctl daemon-reload`.

Checkpoint: `kubectl get nodes` shows m1-m3 `Ready=False` (CNI not initialized), API healthy, etcd 3 members healthy (`sudo k3s etcd-snapshot ls` / `etcdctl endpoint health`).

## 4. Phase 2: bootstrap Cilium (manual, from the laptop)

Use the **same file** that will back the GitOps app: `infra/cilium/environments/homelab/homelab.yaml` (values under the wrapper alias `cilium:`). Notable choices:
- `cni.confPath: /var/lib/rancher/k3s/agent/etc/cni/net.d` and `cni.binPath: /var/lib/rancher/k3s/data/cni`. **k3s does not use `/etc/cni/net.d` or `/opt/cni/bin`** (verified on m1 in `containerd/config.toml`); the upstream chart defaults would silently never be picked up.
- `ipam.mode: kubernetes`, `routingMode: tunnel`, `tunnelPort: 8472`, `devices: "eth0 enp+"`, `k8sServiceHost: 192.168.0.20`.
- `enableLBIPAM: false` and `defaultLBServiceIPAM: none` so Cilium does not compete with MetalLB.
- Hubble, Envoy, Prometheus metrics all off. The render has no Secrets, so no cert-drift issue in phase 1 (re-check when Hubble is enabled).

Install with the **wrapper chart** so the rendered output equals what Argo will render:
```bash
cd charts/cilium && helm dependency build
helm upgrade --install cilium . -n kube-system \
  -f ../../infra/cilium/environments/homelab/homelab.yaml --wait --timeout 10m
```
(or `helm template ... | kubectl apply --server-side -f -` to avoid creating a Helm release secret at all, which makes adoption in Phase 3 cleaner; see 5.3).

Verify as nodes become Ready:
1. `kubectl -n kube-system rollout status ds/cilium`, `deploy/cilium-operator`; `cilium status --wait`.
2. `kubectl get nodes` → m1-m3 Ready. `kubectl get ciliumnodes` shows pod CIDRs `10.42.x.0/24`.
3. **Bring workers back:** `ssh w1@w1 sudo systemctl start k3s-agent` then w2. Confirm they join Ready and get Cilium pods.
4. `kubectl uncordon` all nodes.
5. Core services in order: CoreDNS → sealed-secrets → cert-manager → Argo CD → Longhorn manager/CSI → MetalLB speakers (hostNetwork, should already be fine) → Envoy gateway → Tailscale operator and `ts-*` proxies → everything else.
6. Restore workloads: un-hibernate CNPG, scale NATS back up, wait for Longhorn volumes healthy.
7. `cilium connectivity test` (run once; it creates a `cilium-test` namespace; delete after). Expect some tests to need Hubble or external egress targets; record expected skips.
8. Functional checks:
   - pod→pod across nodes (CP↔worker, arm64↔amd64)
   - pod→ClusterIP service and DNS
   - LAN → `192.168.0.249` (Envoy), `blocky` VIP DNS, with `externalTrafficPolicy: Local` (src IP preserved with kube-proxy is unchanged)
   - Plex path through Tailscale `ts-homelab-gateway`, Blocky over Tailscale
   - Longhorn replica traffic, CNPG replication, NATS cluster
   - Prometheus targets (kubelet/node-exporter, then Cilium once ServiceMonitors enabled), CrowdSec agent
   - Argo CD can reach GitHub (egress), all apps return to Synced/Healthy
9. Watch for the usual k3s+Cilium problems: stale `iptables` KUBE-* chains from flannel era (reboot fixes), `tailscale0` MTU interplay (Cilium auto-detects MTU from `devices`; verify pod MTU = 1450 on VXLAN over 1500 NIC), and pods that kept old sandbox netns (restart any pod still showing a flannel-era IP: `kubectl get pods -A -o wide | grep -v '10.42'` should be empty of anomalies).

Rollback (valid until Phase 3 is merged and for a while after):
```bash
helm uninstall cilium -n kube-system        # or kubectl delete the manual manifests
# on every node: remove /etc/cni/net.d/05-cilium.conflist, ip link delete cilium_vxlan cilium_host cilium_net
# on servers: remove flannel-backend / disable-network-policy from config.yaml
sudo systemctl restart k3s; sudo systemctl restart k3s-agent   # then reboot node
```
Because the pod CIDR and node `spec.podCIDR` are unchanged, flannel comes back with the same subnets. Worst case restore from the etcd snapshots.

## 5. Phase 3: translate the bootstrap to GitOps

### 5.1 One values file, no drift
The file in `infra/cilium/environments/homelab/homelab.yaml` is what was installed in Phase 2. After install, run `helm get values cilium -n kube-system -a > /tmp/applied.yaml` and diff against the repo file; fix any difference by editing the repo file (never by hand-editing the cluster).

### 5.2 Things that will cause perpetual Argo diffs (fix before enabling the Application)
- **Auto-generated TLS secrets** (`cilium-ca`, `hubble-server-certs`, `hubble-relay-client-certs`, `clustermesh-*`): `helm template` regenerates random certs on every render. Choose one:
  - `tls.ca.certValidityDuration` + `hubble.tls.auto.method: cronJob` (certgen CronJob owns the secrets; add `ignoreDifferences` for those Secrets' `data`), or
  - `hubble.tls.auto.method: certmanager` using the in-cluster cert-manager (preferred, fits the repo; needs a `ClusterIssuer`/CA issuer for Cilium; chicken-and-egg only matters when Hubble is enabled).
  Phase 1 has Hubble off, so only `cilium-ca` is affected; confirm which secrets exist after install with `kubectl -n kube-system get secret | grep -iE 'cilium|hubble'`.
- **Operator/agent config checksum annotations** are derived from the ConfigMap and should be stable across renders. Verify by rendering twice and diffing.
- **`cilium-config` ConfigMap** lists derived values (e.g. `devices`); fine as long as the values are explicit.
- Argo `ignoreDifferences` for `CiliumNode`/`CiliumIdentity`/`CiliumEndpoint` are runtime objects, not rendered; add them to the app's `resource.exclusions` in `argocd-cm` (Cilium docs recommend excluding `CiliumIdentity` and `CiliumEndpointSlice`, otherwise Argo is slow).

### 5.3 Adopt, don't reinstall
Argo manages the resources via server-side apply on top of what Helm created. Steps:
1. If installed with `helm upgrade --install`: Argo will see matching live objects. After first sync succeeds, delete the Helm release record only (resources stay): `kubectl -n kube-system delete secret -l owner=helm,name=cilium`. (If you installed with `helm template | kubectl apply`, skip this.)
2. Ensure sync options: `ServerSideApply=true`, `ApplyOutOfSyncOnly=true`, `CreateNamespace` not needed (kube-system), **do not enable `Replace=true`**.
3. Set `prune: true`, `selfHeal: true` per repo convention, but first do one **manual sync with `--dry-run`/diff** and confirm no resource would be deleted or restarted.
4. `infra/applications/cilium.yaml` must list `argocd` project `infra` destinations including `kube-system`, and the app must be excluded from any cluster-wide prune hazard (use `Prune=false` annotation on the CRDs and on `cilium-ca`).

### 5.4 Merge sequence
1. PR A (already merged in 2.3): chart + values + (unlisted) Application + Kargo/hydrator wiring.
2. PR B: add `cilium.yaml` to `infra/applications/kustomization.yaml`; if using the `homelab` branch, ensure `render-homelab` (or hydrator) has produced the rendered manifest first. Merge, then sync `parent` and `cilium`.
3. Verify: app `Synced/Healthy`, no pod restarts (`kubectl -n kube-system get pods -l k8s-app=cilium -w`; AGENTS.md rule: a chart/label bump restarts pods, so ensure rendered labels match what is installed; mismatched `helm.sh/chart` or checksum labels will roll the agent DaemonSet, which is a brief per-node datapath blip but not an outage).
4. Update `AGENTS.md` (CNI = Cilium, `devices` note), `docs/diagrams` source YAML if it mentions flannel, and the Renovate config so the Cilium chart is tracked (Kargo warehouse watches `charts/**`; add chart-version bump handling as for other A2 components).
5. Cleanup: remove the manual-install notes, delete the saved flannel configs after the soak period.

### 5.5 Upgrade safety afterwards
Cilium upgrades must go one minor at a time, with `cilium upgrade-compat`/pre-flight values per release notes (`upgradeCompatibility`). Do not let Renovate automerge Cilium: pin as a manual/major-approval package.

## 6. Follow-ups (separate PRs, one at a time)

1. **Hubble** (relay + UI, cert-manager TLS, ServiceMonitors once kube-prometheus-stack CRDs exist; HTTPRoute on `hubble.int.kyledev.co`). Matches the AGENTS.md note that pod-level DNS attribution belongs to the CNI.
2. **Kube-proxy replacement:** set `kubeProxyReplacement: true`, add `disable-kube-proxy: true` to k3s server config, roll servers one at a time. Re-test MetalLB `externalTrafficPolicy: Local`, Blocky source-IP behaviour, and hostPort/NodePort users. Another short disruption window.
3. **Replace MetalLB with Cilium L2 announcements + LB-IPAM** (`192.168.0.21/32`, `.230-.250`), and optionally kube-vip stays only for the API VIP. Removes `charts/metallb`, `infra/metallb`. Only after KPR is stable.
4. **Network policies:** start with default-allow, add `CiliumNetworkPolicy`/`CiliumClusterwideNetworkPolicy` with Hubble in audit mode first; replaces/complements Kyverno generate rules if any. CrowdSec/Envoy ext-authz and Tailscale proxies need explicit allowances.
5. Optional: native routing (`routingMode: native`, `autoDirectNodeRoutes`, `ipv4NativeRoutingCIDR: 10.42.0.0/16`) since all nodes share `192.168.0.0/24`; drops VXLAN overhead.

## 7. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Whole-cluster outage window incl. LAN DNS (Blocky) | secondary DNS, quiet-hours, time-boxed with rollback trigger |
| etcd quorum loss while restarting CPs | strictly one CP at a time, wait for member healthy, snapshots first |
| Cilium attaches to `tailscale0` | explicit `devices`, verify with `cilium status`/`cilium-dbg status` |
| Raspberry Pi kernel missing BPF options | check config in 2.1 before scheduling the window; if missing, stop |
| Agents join via Tailscale IP while Tailscale pods are down | move agents to the kube-vip VIP before the window |
| Argo races manual install | Application not listed until Phase 3; pause auto-promotion/pruning |
| Perpetual diff on generated certs | section 5.2 before enabling the app |
| Longhorn replica loss with only 2 worker nodes | detach volumes first, confirm healthy before and after |
| Pods keep old netns/IPs | reboot nodes, restart any non-Cilium-IP pod |

## 8. Go/no-go checklist for the window
- [ ] Section 2.1 facts verified, BPF kernel options present on both arch/kernels
- [ ] etcd snapshots off-node, CNPG + Longhorn backups confirmed
- [ ] PR A merged, `helm template` of the wrapper chart renders cleanly twice with identical output
- [ ] Cilium images pre-pulled on all 5 nodes
- [ ] Secondary DNS in place; window announced
- [ ] Rollback commands rehearsed and copied to the laptop
