# Flannel -> Cilium migration: plan and agent runbook

Audience: the next coding agent that will carry this out with the repo owner (Kyle) in the loop.
Supersedes the earlier draft `docs/plans/flannel-to-cilium-migration.md` where they differ (this file is the corrected, executable version).

> **Read first.** This migration takes the **whole cluster offline for roughly 30-60 minutes of planned work; budget 90**, including LAN DNS (Blocky) and anything behind the gateway. You must NOT start Phase 2 or later without an explicit "go" from the user in the current session, and must stop at every `[HUMAN GATE]`. **Decision points (T = outage start):**
> - **T+45 rollback checkpoint:** all three control planes restarted on the new config **and** Cilium agents Ready on all three, **and** at least one worker rejoined. If not, start rollback (§9) now. Rollback itself needs ~45 minutes (server restarts, mandatory reboot of all 5 nodes with etcd gates, CNPG/replica restore), so a later decision overruns the window.
> - **T+90 hard abort:** if Gate 2 has not been reached, stop and propose rollback (§9) to the user. Worst case incl. rollback from T+45 is about 90 minutes; from T+90 it is about 135. Tell the user this at Gate 1.
> - Optional reboots (5.7) and `cilium connectivity test` (6.5) consume window time; budget for them.

---

## 0. Rules of engagement for the agent

1. **Read-only first.** Phase 0 (§3) is strictly read-only (kubectl get, ssh + read commands). No mutating command is run before the user approves the Phase 0 report at Gate 0. Phase 1 (§4) is preparation: it **does mutate** (merging PRs, pre-pulling images, etcd snapshots, a worker `--server` change) but is non-disruptive and only starts after Gate 0. The outage starts only at Phase 2 (§5), after Gate 1.
2. **Never push to `main`; never bypass branch protection.** All repo changes go through PRs. Before any `git push`, run `git branch --show-current` and confirm the remote target. Use explicit refspecs (`git push origin <branch>:<branch>`); some local branches track `origin/main`.
3. **Do not commit** `AGENTS.md`, `out.md`, or `docs/plans/source-hydrator-migration.md` unless the user asks; they are the owner's local changes.
4. **No fragile glue and no one-off live fixes as "the solution"** (repo `AGENTS.md`, "Fix Quality Rules"). Manual cluster operations in this runbook are explicitly labelled as part of the planned window; anything else that is manual must be reflected back into git.
5. **Stop on surprise.** If any step's expected output does not match, stop, report, and ask. Do not improvise on etcd, k3s config, or node state.
6. **Control one control-plane at a time.** Never have two of m1/m2/m3 down simultaneously (etcd quorum is 2 of 3).
7. **Record everything.** Keep a running log at `~/cilium-migration-backup/cilium-migration-<date>.log` (commands run, node states, timestamps). Everything you want to survive a laptop reboot (log, snapshots, node YAML, replica counts) lives in `~/cilium-migration-backup/`, not `/tmp`. Save pre-change copies of every file you edit on a node next to it as `<file>.pre-cilium`.
8. SSH access: `ssh m1@m1`, `ssh m2@m2`, `ssh m3@m3`, `ssh w1@w1`, `ssh w2@w2`. Passwordless `sudo` works on m1 and w1 (confirm on the others). Use `rtk`-prefixed commands for local shell where sensible (repo/user convention).

---

## 1. Cluster facts (observed 2026-12, verify they still hold)

| Item | Value |
|---|---|
| Distro | k3s v1.37.3+k3s1, embedded etcd, containerd 2.3.7-k3s1 |
| Control plane | `m1` 192.168.0.90, `m2` 192.168.0.76, `m3` 192.168.0.158. Raspberry Pi, **arm64**, Ubuntu 26.04, kernel `7.0.0-1024-raspi`, NIC `eth0` |
| Workers | `w1` 192.168.0.98 (NIC `enp1s0`), `w2` 192.168.0.224 (NIC unverified). **amd64**, Ubuntu 24.04, kernel `6.8.0-155-generic` |
| CNI today | k3s embedded flannel, `vxlan`, port 8472, VNI 1. Interfaces `flannel.1`, `cni0` per node |
| Pod CIDR | `10.42.0.0/16`, per-node /24: m1=.0, m2=.1, m3=.2, w1=.3, w2=.4 (`node.spec.podCIDR`) |
| Service CIDR | `10.43.0.0/16` (default) |
| kube-proxy | k3s built-in (iptables) |
| API VIP | kube-vip DaemonSet (control-plane nodes only, hostNetwork), `192.168.0.20`, ARP on `eth0`. Hostname `k8s.int.kyledev.co`. **Verified:** the serving certs on m1, m2 and m3 (`:6443`) all contain IP SAN `192.168.0.20` and DNS SAN `k8s.int.kyledev.co`, so workers and Cilium can reach the API through the VIP regardless of which CP holds it |
| LoadBalancer IPs | MetalLB L2 (speaker DaemonSet, hostNetwork). Pool `192.168.0.21/32` + `192.168.0.230-250`. Envoy gateway = `192.168.0.249`. Blocky uses `externalTrafficPolicy: Local` |
| m1 `/etc/rancher/k3s/config.yaml` | `cluster-init: true`, `node-ip`, `tls-san` (incl. 192.168.0.20, k8s.int.kyledev.co, Tailscale name/IP), `disable: [traefik, servicelb, gateway-api-crd]`, OIDC + audit `kube-apiserver-arg`. **No** flannel settings |
| m1 service | `ExecStart=/usr/local/bin/k3s server --cluster-init` |
| Worker join | w1's agent: `--server https://100.123.171.8:6443` (a **Tailscale** IP). w2 not yet inspected |
| k3s CNI paths | **While flannel runs** k3s uses conf dir `/var/lib/rancher/k3s/agent/etc/cni/net.d` (contains `10-flannel.conflist`) and bin dir `/var/lib/rancher/k3s/data/cni`. **With `flannel-backend: none` k3s writes no `cni` section into the containerd config, so containerd falls back to its defaults: conf `/etc/cni/net.d`, bin `/opt/cni/bin`.** Cilium must use the defaults (verified in the 2026-12-17 run; the k3s dirs left nodes `NetworkReady=false`) |
| Kubeconfig auth | The user's normal kubeconfig likely uses **OIDC via PocketID**, which runs inside the cluster. It will stop working during the outage. See 4.1 |
| Stateful / sensitive | Longhorn (replicas only on w1/w2), CNPG, NATS (3 pods on w1/w2), Tailscale operator + `ts-*` proxies (Plex path via `ts-homelab-gateway`), CrowdSec agent DaemonSet, Blocky (LAN DNS), sealed-secrets |
| GitOps | Argo CD (`infra` project allows everything). Kargo renders Helm into the `homelab` branch (`render-homelab` ClusterPromotionTask); app `targetRevision: homelab`. A source-hydrator migration is in progress for some apps (`docs/plans/source-hydrator-migration.md`); infra apps still use the `homelab` branch flow |
| Network policy | None in the repo. No Cilium CRDs installed |

### Facts still to verify (Phase 0 produces these)
- m2/m3 `/etc/rancher/k3s/config.yaml` and unit files; w2 agent flags and NIC name.
- Which node owns Tailscale IP `100.123.171.8`.
- Confirm the versions in section 1 (k3s, Cilium chart, kernels) still match.
- BPF-related kernel config on the Pi kernel and on both amd64 workers.
- Node DNS resolver: does `resolv.conf`/`resolvectl` on nodes point at Blocky (a pod) or the router? Image pulls during the outage depend on it.
- Admission webhooks with `failurePolicy: Fail` whose backends will be unreachable during the outage.

---

## 2. What is already done (as of hand-off)

| Item | Where |
|---|---|
| PR A: Cilium chart, values, Argo Application (unlisted), Kargo project, `render-cilium` step, plan doc | https://github.com/kdwils/homelab/pull/2218 (branch `feat/cilium-chart`, base `main`). Safe to merge any time, no cluster effect |
| PR B: add `cilium.yaml` to `infra/applications/kustomization.yaml` (+ currently also the Argo `resource.exclusions` for Cilium runtime kinds, **to be moved to PR A, see 4.2 step 0**) | https://github.com/kdwils/homelab/pull/2219 (branch `feat/cilium-enable-argocd-app`, stacked on PR A). **The app-enabling part must not merge until the bootstrap is done** |
| Chart | `charts/cilium/` wrapper, dependency `cilium` 1.20.6 from `https://helm.cilium.io` |
| Values (single source of truth, bootstrap == GitOps) | `infra/cilium/environments/homelab/homelab.yaml` (values under alias key `cilium:`) |
| Argo app | `infra/applications/cilium.yaml` (`project: infra`, ns `kube-system`, `targetRevision: homelab`, `ServerSideApply=true`, `ApplyOutOfSyncOnly=true`) |
| Kargo | `apps/kargo/resources/projects/cilium.yaml`; `render-cilium` step in `apps/kargo/resources/tasks/render-homelab.yaml` -> `./target/infra/cilium/environments/homelab/manifest.yaml`, `releaseName: cilium`, `namespace: kube-system` |

Key values decisions (already encoded in the values file):
- `ipam.mode: kubernetes` + `k8s.requireIPv4PodCIDR: true`: keep the existing node `/24`s. No re-IPing; rollback to flannel reuses the same subnets.
- `routingMode: tunnel`, `tunnelProtocol: vxlan`, `tunnelPort: 8472`.
- `kubeProxyReplacement: false` (phase 1). Keep k3s kube-proxy, MetalLB, kube-vip.
- `devices: "eth0 enp+"` so Cilium never attaches to `tailscale0`. **Verify w2's NIC matches `enp+`.**
- `k8sServiceHost: 192.168.0.20`, `k8sServicePort: 6443`.
- `cni.confPath: /etc/cni/net.d`, `cni.binPath: /opt/cni/bin`, `cni.exclusive: true` (containerd defaults once flannel is off; see §1).
- `enableLBIPAM: false`, `defaultLBServiceIPAM: none` (MetalLB owns LB IPs).
- Hubble, Envoy, Prometheus metrics: off. `operator.replicas: 2`. Agent request 100m/256Mi.
- The chart renders **no Secrets** with these values and renders byte-identically twice, so there is no cert drift in phase 1.

---

## 3. Phase 0: read-only pre-flight (agent does this now)

Produce a report for the user. No mutations.

```bash
# Local tooling
which helm kubectl cilium gh; helm version --short; kubectl version --client

# Cluster
kubectl get nodes -o wide
kubectl get pods -A -o wide | grep -v Running | grep -v Completed
kubectl -n longhorn-system get volumes.longhorn.io -o custom-columns=NAME:.metadata.name,STATE:.status.state,ROBUST:.status.robustness
kubectl get clusters.postgresql.cnpg.io -A
kubectl get pvc -A
kubectl get validatingwebhookconfigurations,mutatingwebhookconfigurations \
  -o custom-columns=NAME:.metadata.name,FAIL:.webhooks[*].failurePolicy,NSSEL:.webhooks[*].namespaceSelector
kubectl -n argocd get sts,deploy
kubectl get applications -n argocd | grep -v "Synced *Healthy"

# Pods that need a registry at (re)start: imagePullPolicy Always, :latest, or untagged
kubectl get pods -A -o json | jq -r '.items[] | .metadata.namespace as $n | .metadata.name as $p | .spec.containers[] | select(.imagePullPolicy=="Always" or (.image|endswith(":latest")) or ((.image|split("@")[0]|split("/")|last|contains(":"))|not)) | "\($n)/\($p) \(.image)"'

# API VIP SAN check on every CP (macOS LibreSSL has no -ext; use -text)
for ip in 192.168.0.90 192.168.0.76 192.168.0.158; do echo "== $ip"; echo | openssl s_client -connect $ip:6443 2>&1 | openssl x509 -noout -text | grep -E "192.168.0.20|k8s.int.kyledev.co"; done

# Baseline: client source IP Envoy sees for a LAN client (record for 6.5)
kubectl -n envoy-gateway-system logs -l app.kubernetes.io/name=envoy --tail=50 2>&1 | head -50

# Per node (m1 m2 m3 w1 w2)
ssh N@N 'sudo cat /etc/rancher/k3s/config.yaml 2>&1; systemctl cat k3s k3s-agent 2>&1 | grep -A8 ExecStart; ip -br link; ip -br addr show tailscale0'
ssh N@N 'resolvectl status 2>&1 | head -20; cat /etc/resolv.conf'
ssh N@N 'sudo grep -nE "conf_dir|bin_dirs" /var/lib/rancher/k3s/agent/etc/containerd/config.toml; sudo ls /var/lib/rancher/k3s/agent/etc/cni/net.d'
ssh N@N 'f=/boot/config-$(uname -r); [ -r "$f" ] && C="cat $f" || C="zcat /proc/config.gz"; $C | grep -E "CONFIG_(BPF|BPF_SYSCALL|BPF_JIT|BPF_EVENTS|NET_CLS_BPF|NET_SCH_INGRESS|NET_SCH_FQ|NET_CLS_ACT|CGROUP_BPF|CRYPTO_USER_API_HASH|VXLAN|NETFILTER_XT_SET)="'
# Config says "=m" is not enough on Ubuntu (Pi): the module file must actually be installed (linux-modules-extra-*)
ssh N@N 'for m in vxlan ip_set xt_set sch_ingress cls_bpf act_bpf sch_fq; do modinfo $m >/dev/null 2>&1 && echo "ok $m" || echo "MISSING $m"; done; dpkg -l | grep -E "linux-modules-extra" || echo "no modules-extra pkg"; networkctl list 2>/dev/null | head -20'
# etcdctl for the 5.6 health gate (CPs only): present? (k3s does NOT bundle it)
ssh mX@mX 'command -v etcdctl || echo "etcdctl missing"'
ssh N@N 'mount | grep -E "bpf|cgroup2"; df -h /var/lib/rancher | tail -1'
ssh N@N 'sudo tailscale ip -4' # find the owner of 100.123.171.8

# Render check of the chart (must be identical twice)
# Use a scratch copy so the repo working tree stays untouched (helm dependency build writes charts/ and Chart.lock)
S=$(mktemp -d); cp -R charts/cilium "$S/cilium"; (cd "$S/cilium" && helm dependency build)
for i in 1 2; do helm template cilium "$S/cilium" -n kube-system -f infra/cilium/environments/homelab/homelab.yaml --include-crds > /tmp/r$i.yaml; done; cmp /tmp/r1.yaml /tmp/r2.yaml && echo IDENTICAL
# Cilium operator + agent must tolerate cordon / not-ready taints (needed in 5.3/6.2)
grep -nA4 "tolerations:" /tmp/r1.yaml | head -30
```

**Go/no-go criteria for the report:**
- Required BPF kernel options are present (as built-in `=y` or `=m`) on arm64 Pi kernel **and** the amd64 kernels, **and** every listed module is actually loadable (`modinfo` ok). On the Ubuntu Pi nodes `vxlan`, `ip_set`/`xt_set`, `sch_ingress`, `cls_bpf` often live in `linux-modules-extra-raspi`. If a module is missing, `sudo apt install linux-modules-extra-$(uname -r)` is a Phase 1 prerequisite (needs the user's OK; a reboot may be needed, do it one CP at a time with the etcd gate from 5.6). Otherwise: **NO-GO**, report.
- `192.168.0.20` and `k8s.int.kyledev.co` appear in the serving cert SANs of all three CPs (verified 2026-12; re-check).
- `etcdctl` is available on all three CPs (k3s does not bundle it; `sudo apt install etcd-client` or copy a matching arm64 binary into `/usr/local/bin`). The 5.6 gate depends on it.
- Pods using `imagePullPolicy: Always`/`:latest`: list them in the report. They cannot restart while the registry or DNS is unreachable. This is only acceptable if node resolvers have a non-cluster fallback (next bullet) and Blocky is brought back first in 6.4.
- `networkctl list` on nodes: no `cilium_*` or `lxc*` interface may be managed by systemd-networkd/netplan after install (checked in 6.2). If Phase 0 shows a catch-all `.network`/netplan match, report it before the window.
- All Longhorn volumes healthy, all Argo apps Synced/Healthy, no crash-looping pods.
- w2's NIC name matches `eth0` or `enp*`; if not, change `devices` in the values (new PR commit) before continuing.
- Each webhook with `failurePolicy: Fail` either excludes `kube-system` (Cilium lives there) or is explicitly accepted by the user. Webhook backends will be unreachable during the outage.
- Node DNS: if nodes resolve through Blocky (a pod on this cluster) image pulls will fail during the outage; **pre-pulling is mandatory** (4.2), the user should know DNS is down for the LAN, and nodes **must** have a non-cluster fallback resolver (router) so Blocky itself can pull/start.

**[HUMAN GATE 0]** Present the report; get approval of: window date/time, decision on moving agents from the Tailscale IP to the VIP (recommended: yes, done in Phase 1 as a separate change, see 4.4), secondary LAN DNS in place (router/DHCP fallback), the T+45 rollback checkpoint and worst-case duration (header), the `linux-modules-extra` install if needed, and confirmation that PR A (with the Argo exclusions moved into it) is okay to merge.

---

## 4. Phase 1: preparation (low risk, mostly additive)

### 4.1 Window-only admin access
The user's kubeconfig probably uses OIDC (PocketID in-cluster). It breaks during the outage. Create a temporary client-cert kubeconfig:
```bash
ssh m1@m1 'sudo cat /etc/rancher/k3s/k3s.yaml' | sed 's#https://127.0.0.1:6443#https://192.168.0.20:6443#' > /tmp/cilium-admin.kubeconfig
chmod 600 /tmp/cilium-admin.kubeconfig
export KUBECONFIG=/tmp/cilium-admin.kubeconfig
kubectl get nodes
```
Use this for the whole window. During control-plane restarts the VIP can flap for ~5 s; if it does, point a second kubeconfig at a specific healthy control plane (`https://192.168.0.76:6443`). `rm` the file at the end.

### 4.2 Merge PR A, get the rendered manifest, pre-pull images
0. **Move the Argo `resource.exclusions` hunk** (CiliumIdentity/CiliumEndpoint/CiliumEndpointSlice/CiliumNode) from PR B (#2219) into PR A (#2218) (cherry-pick onto `feat/cilium-chart`, drop from `feat/cilium-enable-argocd-app`; explicit refspec push, per rules). Reason: the Argo controller is resumed at the end of 6.4, well before PR B merges, and without exclusions its cluster cache would watch Cilium's high-churn identity/endpoint objects. PR B then contains only the `kustomization.yaml` line. The Argo config change restarts argocd components; do that merge before the window (here), not during it.
1. Ask the user to merge PR A (#2218). Kargo's `homelab-project` will render `infra/cilium/environments/homelab/manifest.yaml` and open a PR against the `homelab` branch. **Ask the user to merge that homelab PR** (manual approval per repo workflow). Do not merge it yourself without being told. Before the user merges, check the PR diff: it should touch only `infra/cilium/**`. Because `render-homelab` renders every app, unrelated rendered changes may ride along; if so, tell the user and let them decide.
2. Confirm: `git fetch origin homelab && git show origin/homelab:infra/cilium/environments/homelab/manifest.yaml | head`.
3. Compare to a local render; they must be equal modulo ordering. Normalise both sides and diff:
   ```bash
   norm() { yq ea '[.] | sort_by(.kind, .metadata.namespace, .metadata.name) | .[] | splitDoc' "$1"; }
   helm template cilium charts/cilium -n kube-system -f infra/cilium/environments/homelab/homelab.yaml --include-crds > /tmp/local.yaml
   git show origin/homelab:infra/cilium/environments/homelab/manifest.yaml > /tmp/rendered.yaml
   diff <(norm /tmp/local.yaml) <(norm /tmp/rendered.yaml) && echo EQUAL
   ```
   (Run `helm dependency build` in a scratch copy of `charts/cilium`, as in Phase 0.) This file is what Argo will sync later, so **bootstrapping from it makes the GitOps handoff a zero diff by construction.** Fallback if the render PR is delayed: use the local `helm template` output (same command as the Kargo task: `helm template cilium charts/cilium -n kube-system -f infra/cilium/environments/homelab/homelab.yaml --include-crds`).
4. Extract image list and pre-pull on all 5 nodes (multi-arch). Images must land in containerd's `k8s.io` namespace, otherwise kubelet will not see them (plain `k3s ctr images pull` uses the `default` namespace and is useless here):
   ```bash
   git show origin/homelab:infra/cilium/environments/homelab/manifest.yaml \
     | grep -E "^\s+(- )?image:" | awk '{print $NF}' | tr -d '"' | sort -u > ~/cilium-migration-backup/images.txt
   ssh N@N 'sudo k3s crictl pull <image>'     # for each image, on each node (or: sudo k3s ctr -n k8s.io images pull <image>)
   ssh N@N 'sudo k3s crictl images | grep -E "cilium"'   # verify on every node, expect tag+digest present
   ```
5. If Phase 0 required it, install `linux-modules-extra-$(uname -r)` on the affected nodes now and re-run the `modinfo` check.
6. Install `etcdctl` on the CPs if missing (see Phase 0). Smoke test it:
   `sudo ETCDCTL_API=3 etcdctl --endpoints=https://127.0.0.1:2379 --cacert=/var/lib/rancher/k3s/server/tls/etcd/server-ca.crt --cert=/var/lib/rancher/k3s/server/tls/etcd/server-client.crt --key=/var/lib/rancher/k3s/server/tls/etcd/server-client.key member list -w table` must show 3 started members.
7. Install the `cilium` CLI locally (for `cilium status` and `cilium connectivity test`).

### 4.3 Backups (all must succeed)
```bash
mkdir -p ~/cilium-migration-backup
# on EACH control plane
ssh mX@mX 'sudo k3s etcd-snapshot save --name pre-cilium-$(hostname) && sudo ls -lh /var/lib/rancher/k3s/server/db/snapshots | tail -3'
# copy that node's snapshot off-node to the laptop (name from the ls output above), and verify size > 0
ssh mX@mX 'sudo cat /var/lib/rancher/k3s/server/db/snapshots/<snapshot-file>' > ~/cilium-migration-backup/<snapshot-file>
# k3s files, on EVERY node (servers: config.yaml; all nodes: unit files)
ssh N@N 'sudo cp -a /etc/rancher/k3s/config.yaml /etc/rancher/k3s/config.yaml.pre-cilium'    # servers only; agents may have none
ssh N@N 'for f in /etc/systemd/system/k3s*.service*; do sudo cp -a "$f" "/root/$(basename "$f").pre-cilium"; done'
ssh N@N 'sudo cat /etc/systemd/system/k3s*.service*' > ~/cilium-migration-backup/units-N.txt
kubectl get nodes -o yaml > ~/cilium-migration-backup/nodes-pre-cilium.yaml
kubectl get pods -A -o wide > ~/cilium-migration-backup/pods-pre-cilium.txt
```
- CNPG: confirm a recent successful backup and healthy WAL archiving for every cluster.
- Longhorn: volumes healthy; recent backups/snapshots for important volumes.
- Save the replica counts of everything you will scale down (see 5.2) to `~/cilium-migration-backup/replicas-pre-cilium.json`.

### 4.4 Move worker join URL off Tailscale (separate, pre-window change)
Do this **before** the outage window as its own low-risk change, not during it, so the window has fewer variables. Only if the user approved it at Gate 0.
For each worker, one at a time (w2, then w1): back up the unit file (4.3), change `--server https://100.123.171.8:6443` to `--server https://192.168.0.20:6443` in `/etc/systemd/system/k3s-agent.service` (or its `.env`), then:
```bash
ssh N@N 'sudo systemctl daemon-reload && sudo systemctl restart k3s-agent'
kubectl get nodes   # worker returns Ready before touching the next one
```
Restarting the agent service does not kill running containers. `192.168.0.20` is in the serving cert SAN on all three servers (verified, see §1), so it works whichever CP holds the VIP. Rollback of this change: restore the `.pre-cilium` unit file and restart the agent; it is also listed in §9.

**[HUMAN GATE 1]** Present: PRs merged state, rendered manifest present, images pre-pulled on all nodes, backups done and copied off-node (`~/cilium-migration-backup/`), worker join URL change done and verified (if approved), admin kubeconfig working, secondary DNS ready. The user must say "go" in this session to start the outage window.

---

## 5. Phase 2: spin down (OUTAGE STARTS)

All commands with `KUBECONFIG=/tmp/cilium-admin.kubeconfig`.

### 5.1 Pause GitOps so it cannot fight the window
```bash
kubectl -n argocd scale sts/argocd-application-controller --replicas=0     # confirm the actual name/kind first (sts vs deploy)
# Pause Kargo auto promotions if the user wants (Kargo controller or just note: PRs do not auto-merge, so low risk)
```
With the Argo controller off, nothing reverts the manual scale-downs below. When it resumes (§6.4, as the **last** step of bring-up), selfHeal restores everything to git state.

### 5.2 Quiesce stateful workloads (so volumes detach cleanly)
0. **Suspend CronJobs** so nothing queues up Pending jobs that all fire on restore. Record which were not already suspended, so you only un-suspend those:
   `kubectl get cronjob -A -o json | jq -r '.items[] | select(.spec.suspend != true) | "\(.metadata.namespace) \(.metadata.name)"' > ~/cilium-migration-backup/cronjobs-suspended.txt`, then `kubectl patch cronjob -n <ns> <name> -p '{"spec":{"suspend":true}}'` for each. Also pause Longhorn recurring jobs and CNPG `ScheduledBackup`s if they are CRs outside this (they are not CronJobs).
1. **Record** all Deployment/StatefulSet replica counts: `kubectl get deploy,sts -A -o json | jq '[.items[] | {kind, namespace: .metadata.namespace, name: .metadata.name, replicas: .spec.replicas}]' > ~/cilium-migration-backup/replicas-pre-cilium.json`.
2. **CNPG:** hibernate every cluster (`kubectl annotate cluster.postgresql.cnpg.io/<name> -n <ns> cnpg.io/hibernation=on`), wait until its pods are gone. Then scale the CNPG operator to 0.
3. Scale to 0, in this order, everything that uses a PVC or is write-heavy: NATS (`nats` ns), then app namespaces (`apps`, `media`, `monitoring`: Prometheus/Loki/Tempo/Alloy as needed). Build the list from `kubectl get pods -A -o json | jq` for pods that mount PVCs.
   **Operator-managed workloads must be stopped at the operator**, otherwise the operator re-creates or rescales them: scale the operator Deployment (e.g. prometheus-operator in `kube-prometheus-stack`) to 0 **first**, then the StatefulSets it manages (Prometheus, Alertmanager). Check each stateful workload for an owning controller (`kubectl get sts -A -o json | jq '.items[] | {name: .metadata.name, owner: .metadata.ownerReferences}'`) before scaling it directly. Record the operators in the replicas file as well.
4. **Do not scale down** `longhorn-system`, `kube-system` (kube-vip, coredns, sealed-secrets), `metallb-system`, `argocd` (other than the controller), `cert-manager`, `kyverno`, `envoy-gateway-system`: they stop when pods are killed. **Caveat:** once nodes are NotReady/stopped, the node-lifecycle controller adds `not-ready`/`unreachable` NoExecute taints and evicts pods carrying the default 300 s toleration. After ~5 minutes these Deployment pods are deleted and sit Pending, then all schedule at once when nodes return (DaemonSets and anything tolerating the taints are unaffected). So for these namespaces 6.4 step 2 is *verify in order*, not *start in order*. If strict ordering matters for one of them (e.g. kyverno before apps), scale it to 0 as well (record in the replicas file) and bring it up explicitly.
5. Wait until `kubectl -n longhorn-system get volumes.longhorn.io` shows no volume `attached` (all `detached`). If some remain attached, find and stop the consumers. **Do not stop the worker agents while a Longhorn volume is attached.**

### 5.3 Cordon
```bash
kubectl cordon m1 m2 m3 w1 w2
```

### 5.4 Stop workers (w2, then w1)
```bash
ssh w2@w2 'sudo systemctl stop k3s-agent && sudo k3s-killall.sh'
ssh w1@w1 'sudo systemctl stop k3s-agent && sudo k3s-killall.sh'
ssh N@N 'ip -br link | grep -E "flannel|cni0" || echo clean'    # expect "clean"
ssh N@N 'sudo rm -f /var/lib/rancher/k3s/agent/etc/cni/net.d/10-flannel.conflist'
```
`k3s-killall.sh` stops all containers, removes flannel/cni0 and strips the `KUBE-`/`CNI-`/flannel iptables chains (other chains such as Tailscale's are left alone). If `flannel.1`/`cni0` remain: `sudo ip link delete flannel.1; sudo ip link delete cni0`.

### 5.5 Change server config on all three control planes (while they are still running; nothing is read until restart)
Add to `/etc/rancher/k3s/config.yaml` on **each** of m1, m2, m3 (back up first):
```yaml
flannel-backend: none
disable-network-policy: true
```
Do NOT change `cluster-cidr`, `service-cidr`, and do NOT add `disable-kube-proxy` (phase 1 keeps kube-proxy). If m2/m3 use CLI flags in the unit instead of a config file (Phase 0 finding), put the same keys in `/etc/rancher/k3s/config.yaml` anyway (k3s merges config file and flags), and report the situation to the user.

### 5.6 Restart control planes one at a time: m3, then m2, then m1 (the `cluster-init` node last)
For each node X:
```bash
ssh X@X 'sudo systemctl stop k3s && sudo k3s-killall.sh'
ssh X@X 'sudo rm -f /var/lib/rancher/k3s/agent/etc/cni/net.d/10-flannel.conflist; sudo ip link delete flannel.1 2>/dev/null; sudo ip link delete cni0 2>/dev/null'
ssh X@X 'sudo systemctl start k3s'
```
Between nodes, gate on: `kubectl get --raw /readyz` succeeds (use a kubeconfig pointed at a healthy CP while another restarts), node X is registered (it will be `NotReady`, expected), **and etcd is healthy with 3 members**. k3s does not bundle `etcdctl`; use the one installed in 4.2 on the restarted node:
```bash
E='sudo ETCDCTL_API=3 etcdctl --endpoints=https://127.0.0.1:2379 --cacert=/var/lib/rancher/k3s/server/tls/etcd/server-ca.crt --cert=/var/lib/rancher/k3s/server/tls/etcd/server-client.crt --key=/var/lib/rancher/k3s/server/tls/etcd/server-client.key'
ssh X@X "$E endpoint health --cluster"       # all 3 healthy
ssh X@X "$E member list -w table"            # 3 members, all started, none learner
```
`kubectl get --raw /readyz/etcd` only shows the API server's own etcd connection; `kubectl get nodes` proves nothing about etcd.
**T+45 checkpoint (header):** evaluate after the last CP restarts and Cilium is installed (6.2). Wait for the previous node before restarting the next. Verify kube-vip re-establishes `192.168.0.20` (`ping`, `curl -k https://192.168.0.20:6443/readyz`).

Verify flannel is **not** coming back: `ssh X@X 'ip -br link | grep -E "flannel|cni0" || echo none'`.

### 5.7 (Optional but recommended) reboot each node once, one control plane at a time
Clears leftover iptables/conntrack/netns. If you do this, you may fold the reboot into 5.6 for each control plane (stop, killall, remove flannel files, **reboot instead of start**) to save a round of waiting; the etcd health gate above still applies before the next node. Wait for each CP to be back (API healthy, etcd member joined) before rebooting the next. Workers can be rebooted while their agents are stopped.

**Checkpoint:** API reachable via VIP; m1-m3 `NotReady` (CNI not initialised); no `flannel.1`/`cni0` anywhere; `kubectl get pods -A` shows pods stuck/Pending: expected.

---

## 6. Phase 3: bootstrap Cilium (still outage)

### 6.1 Install
Preferred (identical to what Argo will apply; no Helm release secret created):
```bash
git show origin/homelab:infra/cilium/environments/homelab/manifest.yaml > /tmp/cilium-manifest.yaml
kubectl apply --server-side --force-conflicts -f /tmp/cilium-manifest.yaml
```
Fallback if the homelab branch has no render: local `helm template cilium charts/cilium -n kube-system -f infra/cilium/environments/homelab/homelab.yaml --include-crds | kubectl apply --server-side --force-conflicts -f -`.
Do **not** `helm install`: it would create a Helm release that has to be deleted later.

### 6.2 Watch it come up
```bash
kubectl -n kube-system get pods -l 'app.kubernetes.io/part-of=cilium' -o wide -w
kubectl -n kube-system rollout status ds/cilium --timeout=10m
kubectl -n kube-system rollout status deploy/cilium-operator --timeout=5m
cilium status --wait
kubectl get nodes          # m1-m3 should become Ready as the conflist is written
kubectl get ciliumnodes -o custom-columns=NAME:.metadata.name,CIDR:.spec.ipam.podCIDRs
```
Expected: CIDRs equal each node's `10.42.x.0/24`; the agent writes `05-cilium.conflist` into `/etc/cni/net.d/` on each node (verify with `ssh N@N 'ls /etc/cni/net.d'`) and `cilium-cni` into `/opt/cni/bin/`. If nodes stay `NetworkReady=false` (`sudo k3s crictl info`), check which dirs containerd reads (`containerd.log`: "no network config found in ...").

Also check `ssh N@N 'networkctl list | grep -E "cilium|lxc"'`: these must show `unmanaged`. If systemd-networkd/netplan has claimed them, stop and ask (do not improvise `.link`/`.network` files).

If agents crash: `kubectl -n kube-system logs ds/cilium --previous`. Common causes: missing BPF/kernel option, wrong `devices` for a node, API VIP unreachable from the node, `/sys/fs/bpf` not mountable. **In-window fix loop:** the proper path (values PR -> Kargo render -> homelab PR -> merge) is too slow during an outage. The expected path is a labelled temporary unblock in the cluster (e.g. `kubectl -n kube-system edit cm cilium-config` then restart the agents, or a locally rendered manifest re-applied with the fix), logged in the migration log, **then backported to `infra/cilium/environments/homelab/homelab.yaml` via a PR after Gate 2** and re-checked for zero diff in Phase 4. Likely suspects to have ready: `devices`, `cni.confPath`/`cni.binPath`, `k8sServiceHost`/`k8sServicePort`.

### 6.3 Bring workers back
```bash
# (worker --server URL was already changed in 4.4, before the window)
ssh w1@w1 'sudo systemctl start k3s-agent'
ssh w2@w2 'sudo systemctl start k3s-agent'
ssh N@N 'ip -br link | grep -E "flannel|cni0" || echo clean'     # agents must NOT recreate flannel
kubectl get nodes -o wide
```
(Flannel settings are server-driven: agents receive the node config, including the flannel backend, from the server they join, so no agent-side flag is expected.) If `flannel.1` reappears on a worker, stop that agent and report: the server config did not propagate and the agent needs `--flannel-backend=none` handling (do not guess).

Then `kubectl uncordon m1 m2 m3 w1 w2`.

### 6.4 Bring services back (in this order, verifying each)
**Argo CD stays paused until the very end**, otherwise selfHeal restores every scaled-down workload at once and defeats the ordering below. Bring things back manually from `~/cilium-migration-backup/replicas-pre-cilium.json`.
1. CoreDNS: `kubectl -n kube-system rollout status deploy/coredns`; test `kubectl run dnstest --rm -it --image=busybox:1.36 --restart=Never -- nslookup kubernetes.default`.
2. Core (verify, per the eviction caveat in 5.2 step 4): Blocky/LAN DNS first if it is in-cluster, then sealed-secrets, cert-manager, kyverno, Longhorn (manager, CSI; wait volumes healthy), envoy-gateway, metallb speakers. Pods with `imagePullPolicy: Always` need DNS/registry reachable; check them for `ImagePullBackOff`.
3. CNPG: scale the CNPG operator back up first, then un-hibernate each cluster (`kubectl annotate cluster.postgresql.cnpg.io/<name> -n <ns> cnpg.io/hibernation=off --overwrite`). Argo does **not** remove live-only annotations, so this manual step is required. Wait until primary/replicas are ready.
4. NATS, then operators (prometheus-operator etc.), then apps, media, monitoring workloads. Tailscale operator and `ts-*` proxy pods last of the infra. Un-suspend only the CronJobs listed in `cronjobs-suspended.txt`.
5. **Resume Argo CD controller last:** `kubectl -n argocd scale sts/argocd-application-controller --replicas=<original>`. Anything still at the wrong replica count is reconciled to git state. Watch for anything Argo does not restore (HPA/VPA-owned replicas) and fix it from the replicas file.

### 6.5 Validate (all must pass; record results)
- `cilium status` all green; `cilium connectivity test` (creates `cilium-test` namespaces; delete after). Record expected skips (no Hubble, no external egress targets, etc.).
- Pod-to-pod across nodes: CP<->worker and arm64<->amd64; pod->ClusterIP; DNS.
- Pod MTU = 1450 (`kubectl exec ... -- cat /sys/class/net/eth0/mtu`).
- LAN -> `192.168.0.249` (Envoy HTTPRoutes) works; Blocky answers DNS on its VIP, and `externalTrafficPolicy: Local` still preserves client IPs.
- **Source IP seen by Envoy for LAN clients is still a `10.42.x.x` address, matching the Phase 0 baseline** (kube-proxy still SNATs, but via `cilium_host` instead of `cni0`; check Envoy access logs), and a Plex session from the LAN (e.g. the TV) is classified **local**, not remote. Plex's `LanNetworksBandwidth` depends on this.
- Plex path through `ts-homelab-gateway`; Tailscale operator healthy.
- Longhorn volumes healthy; CNPG healthy and replicating; NATS cluster healthy.
- Prometheus targets (kubelet/node-exporter), CrowdSec agents, Argo CD apps Synced/Healthy, Argo can reach GitHub.
- No pod still has a stale flannel-era IP: `kubectl get pods -A -o wide` and restart any outliers.

**[HUMAN GATE 2]** Report validation results. The user declares the window closed (DNS back, services up). Only then continue to GitOps handoff. If validation fails and cannot be fixed quickly: execute the rollback in section 9.

---

## 7. Phase 4: translate the bootstrap to GitOps

Goal: Argo CD owns the Cilium resources with **no diff and no pod restarts**.

1. **Confirm zero diff.** Because you applied the exact `homelab`-branch manifest, Argo should render the same objects. Check `argocd app diff cilium` after the app exists (step 3), or locally: `kubectl diff --server-side -f /tmp/cilium-manifest.yaml` must be empty.
2. Check that nothing was changed live during the window (config via `kubectl edit`, etc.). Anything that was: backport into `infra/cilium/environments/homelab/homelab.yaml` via a PR, let Kargo re-render, and re-apply before step 3.
3. Ask the user to merge **PR B (#2219)** (retarget to `main` first if PR A already merged and GitHub did not auto-retarget). It adds only the Application to `infra/applications/kustomization.yaml` (the Argo `resource.exclusions` already landed with PR A in 4.2).
4. After the `parent` app syncs: `kubectl -n argocd get app cilium`. Expected: `Synced/Healthy`, **no** rollout of Cilium pods (`kubectl -n kube-system get pods -l k8s-app=cilium` ages unchanged). If Argo shows OutOfSync diffs, inspect with `argocd app diff cilium`/the UI and fix via the values/chart or `ignoreDifferences` in `infra/applications/cilium.yaml` (never by suppressing real drift blindly). If syncing would restart agents, **stop** and ask: look for changed labels (`helm.sh/chart`) or checksum annotations.
5. No Helm release exists (installed via `kubectl apply`), so nothing to delete. Only if you used the `helm` fallback (not the normal path): `kubectl -n kube-system delete secret -l owner=helm,name=cilium` (resources stay).
6. Remove the temporary admin kubeconfig: `rm /tmp/cilium-admin.kubeconfig`. Backport any in-window temporary fixes (6.2) to the values via PR. Keep `~/cilium-migration-backup/` for the soak period.
7. Repo docs/cleanup (separate small PR, do not touch the owner's uncommitted `AGENTS.md` changes without asking; coordinate):
   - `AGENTS.md`: record CNI = Cilium, list `cilium` among Pattern A2 components, note k3s `flannel-backend: none` and the k3s CNI paths.
   - Grep for leftovers: `grep -rniE "flannel" --include=*.yaml --include=*.md .` and the diagram source `docs/diagrams/*.yaml`; update.
   - Make sure renovate/Kargo will not auto-merge Cilium minor/major bumps blindly (Cilium upgrades should go one minor at a time with release-note review). Kargo's warehouse tracks the chart; the PR it opens is manual to merge.
8. Soak for 24-72 h, then delete the node-side `*.pre-cilium` backups and leftover `flannel.alpha.coreos.com/*` annotations if desired (cosmetic).

---

## 8. Phase 5: follow-ups (separate PRs, one at a time, each with its own risk review)

1. **Hubble** (relay + UI, TLS via cert-manager issuer, ServiceMonitors once `kube-prometheus-stack` CRDs exist, HTTPRoute `hubble.int.kyledev.co`). Re-check for secret drift on render.
2. **kube-proxy replacement**: `kubeProxyReplacement: true`; add `disable-kube-proxy: true` to server config; rolling restart one CP at a time; re-test MetalLB + `externalTrafficPolicy: Local`, Blocky source IPs, NodePorts. Another short disruption.
3. **Replace MetalLB with Cilium L2 announcements/LB-IPAM** (pool `192.168.0.21/32`, `.230-.250`), only after KPR is stable. kube-vip stays for the API VIP.
4. **Network policies** (default allow; Hubble in audit first); allowances for CrowdSec ext-authz, Tailscale proxies, Longhorn, CNPG, NATS, Envoy.
5. Optional native routing (`routingMode: native`, `autoDirectNodeRoutes`, `ipv4NativeRoutingCIDR: 10.42.0.0/16`) since all nodes share `192.168.0.0/24`.

---

## 9. Rollback

Triggers: etcd trouble, Cilium agents cannot run on a node class (arm64 or amd64), or validation fails and cannot be fixed within the window.

Because the pod CIDR and `node.spec.podCIDR` are unchanged, flannel comes back with the same subnets.
```bash
# 1. remove Cilium (resources only; no Helm release)
kubectl delete -f /tmp/cilium-manifest.yaml          # includes cluster roles, CRDs are operator-created: leave them
# 2. on every node
ssh N@N 'sudo rm -f /etc/cni/net.d/05-cilium.conflist /etc/cni/net.d/*.cilium_bak; sudo rm -f /opt/cni/bin/cilium-cni /opt/cni/bin/loopback'
ssh N@N 'sudo ip link delete cilium_vxlan 2>/dev/null; sudo ip link delete cilium_host 2>/dev/null; sudo ip link delete cilium_net 2>/dev/null'
# 3. on servers: restore the pre-change config (removes flannel-backend/disable-network-policy)
ssh mX@mX 'sudo cp /etc/rancher/k3s/config.yaml.pre-cilium /etc/rancher/k3s/config.yaml'
# 4. restart servers one at a time (stop, k3s-killall.sh, start), then workers
# 5. MANDATORY: reboot every node once (one control plane at a time, wait for etcd health between). k3s-killall.sh only strips KUBE-/CNI-/flannel
#    iptables chains, so CILIUM_* chains and attached BPF programs survive until reboot and will break flannel.
# 6. if you changed worker --server to the VIP (4.4) and want the old state back: restore /root/k3s-agent.service.pre-cilium, daemon-reload, restart agent
# 7. un-hibernate CNPG, restore replicas from ~/cilium-migration-backup/replicas-pre-cilium.json, un-suspend CronJobs, then resume the Argo controller last (same order as 6.4)
```
If the Argo `cilium` app already exists, first delete/disable it (`kubectl -n argocd patch app cilium --type merge -p '{"spec":{"syncPolicy":null}}'`) so it does not recreate resources, and revert PR B.
Worst case (etcd damaged): restore from `/var/lib/rancher/k3s/server/db/snapshots/pre-cilium-*` using `k3s server --cluster-reset --cluster-reset-restore-path=...` (stop and ask the user before doing this).

---

## 10. Known risks and how this plan handles them

| Risk | Handling |
|---|---|
| Total outage incl. LAN DNS | Window announced; secondary DNS; pre-pull images; time-boxed with rollback |
| etcd quorum | One CP at a time; snapshots first; never two down |
| OIDC kubeconfig dies (PocketID is in-cluster) | Client-cert admin kubeconfig for the window (4.1) |
| Argo/Kargo fights manual scale-downs | Argo controller scaled to 0 during the window; resume restores git state |
| Webhooks with `failurePolicy: Fail` block pods during outage | Checked in Phase 0; Cilium is in `kube-system` |
| Longhorn volumes attached when workers stop | Quiesce and detach before stopping agents |
| Cilium binds `tailscale0` | `devices: "eth0 enp+"`, verified |
| Wrong k3s CNI paths | `cni.confPath`/`cni.binPath` set to k3s paths; verified after install |
| Perpetual Argo diff | Phase 1 render has no secrets; bootstrap uses the same render; checked in 7.1 |
| Chart/label change restarts agents on Argo sync | Zero-diff check before PR B; stop if sync would restart agents |
| Worker joins through Tailscale | Move agents to VIP as a separate pre-window change (4.4) |
| Operators re-create scaled-down workloads; CronJobs fire on restore | Stop operators first, suspend CronJobs (5.2) |
| Argo restores everything at once before ordered bring-up | Argo resumed last (6.4) |
| Outage overruns | T+45 rollback checkpoint and T+90 hard abort (header); rollback takes ~45 min |
| Ubuntu Pi kernel lacks module packages Cilium needs | `modinfo` check in Phase 0; install `linux-modules-extra` in Phase 1 |
| NotReady nodes evict pods after ~5 min, defeating ordering | Documented in 5.2 step 4; verify-not-start for those namespaces; scale ordering-critical ones down |
| Pods with `imagePullPolicy: Always` fail while DNS/registry is down | Listed in Phase 0; node fallback resolver required; Blocky first in 6.4 |
| Argo cache churn from Cilium CRs before PR B | Exclusions moved into PR A (4.2 step 0) |
| etcd gate used a non-existent command | `etcdctl` installed and smoke-tested in 4.2; gate in 5.6 |
| Raspberry Pi kernel lacks BPF options | Phase 0 check; NO-GO if missing |

---

## 11. Quick reference

- Plan doc (earlier draft): `docs/plans/flannel-to-cilium-migration.md` (on branch `feat/cilium-chart`).
- Values: `infra/cilium/environments/homelab/homelab.yaml`. Chart: `charts/cilium/`. App: `infra/applications/cilium.yaml`. Kargo: `apps/kargo/resources/projects/cilium.yaml`, `apps/kargo/resources/tasks/render-homelab.yaml`.
- PRs: #2218 (chart, safe), #2219 (enable app, after bootstrap).
- Cilium version: 1.20.6. k3s: v1.37.3+k3s1.
- Human gates: 0 (report), 1 (start window), 2 (declare window closed), plus approval to merge PRs and the homelab render PR.

## 12. Execution notes and corrections (2026-12-17 run; follow these over the text above)

Timeline: outage T0 13:47:43 EST; control planes Ready on Cilium ~T+20; all services back ~T+28; the T+45 checkpoint was met. Total planned work ~30 minutes.

1. **Full-downtime approach instead of rolling control-plane restarts (5.5/5.6).** Because homelab downtime was acceptable, all three control planes were stopped together, given identical `config.yaml`, and rebooted together. Rationale: k3s compares "critical" server args (`flannel-backend`, `disable-network-policy`) against the server it joins, so a rolling restart with new config next to old-config servers might fail with a critical-config mismatch. This was reasoned, not tested; the all-at-once path worked (etcd 3/3, no mismatch). Order: stop workers, stop CPs, remove flannel files, reboot CPs, etcd gate, then continue.
2. **Worker `--server` during the window**: pointed at a control-plane IP (`https://192.168.0.90:6443`), not the VIP (kube-vip is a DaemonSet and only starts after the API is up). Original URLs restored after the window. Use a kubeconfig that targets a node IP too.
3. **Worker reboot (5.7) skipped**: agents were stopped and `k3s-killall.sh` removed flannel links/chains; the workers needed a manual shutdown anyway. Reboot them during soak.
4. **CNI paths**: see §1 (containerd defaults with flannel off). This was the only real blocker.
5. **kube-vip IPVS race after reboot**: the VIP was held but 6443 on it did not forward (IPVS only had one backend). Cilium's init container uses `k8sServiceHost: 192.168.0.20` and hung on "Establishing connection to apiserver" until the kube-vip pods were restarted one at a time. Before Phase 3 run `curl -sk https://192.168.0.20:6443/readyz` (expect 401/ok); if it fails, restart kube-vip pods. Consider `k8sServiceHost` = a node IP or fixing kube-vip startup as a follow-up.
6. **Operator Pending on cordoned nodes**: uncordon the control planes right after applying Cilium (the operator must schedule to create the CRDs the agents wait for).
7. **DaemonSet rolling update stalls with dead nodes**: pods stuck `Terminating`/`Pending` on stopped worker nodes use up `maxUnavailable: 2`; force-delete them and delete the CP agent pods to pick up a changed template.
8. **Stale pod objects after the outage**: delete `Unknown` and `Failed` pods (crowdsec, longhorn CSI) so controllers recreate them.
9. **Pod MTU**: Cilium keeps interface MTU 1500 and sets `mtu 1450` on routes to remote pod CIDRs. The §6.5 "pod MTU = 1450" check should read the routes (`ip route` in a pod).
10. **Envoy source IP for LAN clients**: `10.42.<node>.x` of the node's `cilium_host` (baseline was m3's `flannel.1` 10.42.2.0; now 10.42.2.15). Pass criterion: inside 10.42.0.0/16.
11. **`cilium connectivity test`** takes >25 min when L7 tests time out; consider `--test '!/l7/'` plus a separate L7 investigation. Result on 2026-12-17: all L3/L4 tests passed; `echo-ingress-l7`, `echo-ingress-l7-named-port`, `client-egress-l7`, `client-egress-l7-method`, `client-egress-l7-method-port-range` failed (timeouts/HTTP errors via the embedded Envoy). No policies exist yet, so nothing is affected; investigate before Phase 5 network policies.
12. **Argo CD `resource.exclusions`**: setting it in values REPLACES the chart default list (Endpoints/EndpointSlice, Lease, Authz/Authn reviews, CSR/CertificateRequest, Kyverno reports). Repeat the defaults when overriding, or do not override. Fixed in #2228 (defaults + `CiliumNode`); the override was then replaced by `configs.cm.resourceExclusionsAdditional` (appended to the chart defaults).
13. **Node DNS**: nodes list Blocky (192.168.0.21) first and 192.168.0.19 second; left unchanged. During the outage lookups fell back to .19 without problems.
14. **Phase 4 zero-diff**: after #2226/#2228 and the Kargo render (#2229), `kubectl diff --server-side` of the `homelab`-branch Cilium manifest against the live cluster was empty.
