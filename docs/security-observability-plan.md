# Security Observability Plan

Goal: detect security-relevant events in the cluster that CrowdSec (edge/Envoy traffic only) cannot see.

## Current state

- **Logs:** Alloy DaemonSet (`monitoring/alloy`) tails all pod logs via the Kubernetes API and ships them to Loki (`monitoring/loki`, SingleBinary, 20Gi Longhorn, 7d retention). Grafana has Loki and Tempo datasources.
- **Alerting:** Alertmanager is **disabled** (`monitoring/kube-prometheus-stack`). The Loki ruler is not configured. Nothing can notify today.
- **Blocky:** `queryLog` goes to console, so it is already in Loki but not parsed.
- **Images:** no `latest` tags in any values file at time of writing.
- **NetworkPolicies:** none.
- **Nodes:** `m1`-`m3` (arm64 Raspberry Pi, control-plane/etcd, kernel 7.0), `w1`-`w2` (amd64, kernel 6.8). k3s with embedded flannel. Node configuration is **manual** (no automation).
- **Not collected:** journald, k3s audit log, Kubernetes events.

## Phases

### Phase 0 - Alert delivery (prerequisite)

1. Enable Alertmanager in `monitoring/kube-prometheus-stack/environments/homelab/homelab.yaml`. Receiver (ntfy / Discord / Telegram) via SealedSecret. Route by `severity`: `critical` pages, `warning` goes to a quiet channel, `info` is a digest.
2. Enable the Loki ruler in `monitoring/loki/environments/homelab/homelab.yaml`: `ruler.alertmanager_url`, local rule storage, enable `sidecar.rules` or mount a ConfigMap.
3. LogQL rules (Loki ruler) and PrometheusRules both route to the same Alertmanager.

### Phase 1 - Blocky DNS logs and journald

**Blocky:** add `stage.regex`/`stage.logfmt` in Alloy `loki.process` for the blocky app. Labels: `action` (blocked/resolved/cached), `client_ip`. Keep the query name in the log line (high cardinality).

**journald:** add `loki.source.journal` to Alloy, mount `/var/log/journal` and `/run/log/journal`. Labels: `job="journal"`, `unit`, `node`.

| Alert | Source | Rule idea | Severity |
|---|---|---|---|
| SSHFailedLoginBurst | journal | `sum by (node) (count_over_time({job="journal", unit="ssh.service"} \|~ "Failed password\|Invalid user" [5m])) > 10` | warning |
| SSHLoginFromNewIP | journal | `{unit="ssh.service"} \|= "Accepted"` | warning |
| SudoUnexpected | journal | `{job="journal"} \|= "sudo" \|= "COMMAND"` (daily digest) | info |
| KernelOOM / segfault | journal | `{job="journal"} \|~ "Out of memory\|segfault"` | warning |
| DNSBlockedSpike | Blocky | per-client blocked queries over 10m > 5x 24h baseline | warning |
| DNSHighNXDOMAINRate | Blocky | per-client NXDOMAIN rate above threshold (DGA/malware pattern) | warning |
| DNSNewClientHighVolume | Blocky | client IP unseen in 7d with > N queries | info |
| DNSQueryToTunnelingDomain | Blocky | very long query names (`\|~ "[a-z0-9]{50,}\\."`) | warning |

### Phase 2 - Auth events

> **SKIPPED for now (owner decision). Agents: do not implement Phase 2 or its alerts unless explicitly asked.**

Verify real log formats with `kubectl logs` before writing regexes.

| Alert | App | Rule idea | Severity |
|---|---|---|---|
| PocketIDFailedLogins | pocketid | > 5 failed auth lines in 10m | warning |
| PocketIDAdminAction | pocketid | new OIDC client / user / group | warning |
| VaultwardenFailedLogin | vaultwarden | `"Username or password is incorrect"` > 3 in 10m (includes source IP) | warning |
| VaultwardenAdminPanel | vaultwarden | any `/admin` access | critical |
| ArgoCDManualSync / login | argocd | login events, syncs not initiated by automation | info |
| ArgoCDAppOutOfSyncLong | Prometheus | `argocd_app_info{sync_status="OutOfSync"} == 1` for 30m (drift) | warning |
| GrafanaLoginFailed / CoderLogin | grafana, coder | failed-login counts | warning |
| KargoManualPromotion | kargo | promotions not from auto-promotion | info |
| HomelabBranchUnexpectedPush | GitHub webhook (optional) | push to `homelab` by anyone other than Kargo | critical |

### Phase 3 - k3s API audit logging (manual node rollout)

Because node config is manual, the repo holds the runbook and files as source of truth, plus a drift alert.

**Collection:** Alloy reads the audit log from a dedicated read-only hostPath mount at `/var/lib/rancher/k3s/server/logs/` (`audit.log`, root-owned, mode 0600; k3s has no default `audit-log-path`, it must be set explicitly). Alloy runs as root (image default) to read the root-only audit log and the journal; do not set `runAsNonRoot`/`runAsUser` on it. It is hardened with `allowPrivilegeEscalation: false`, dropped capabilities and read-only mounts. (Already added to the Alloy values: mount, `local.file_match`, `loki.source.file`, `stage.json`.) Original wording: add `local.file_match` + `loki.source.file` (+ `stage.json`) to Alloy. Labels: `verb`, `resource` only; leave user/namespace/code in the log line.

**Per control-plane node, one at a time** (`m1`, `m2`, `m3`; wait for `Ready` between):

1. Copy the policy below to `/var/lib/rancher/k3s/server/audit-policy.yaml`
2. Append to the existing `kube-apiserver-arg` list in `/etc/rancher/k3s/config.yaml` (a drop-in would replace the list, not append):
   ```yaml
   kube-apiserver-arg:
     - audit-policy-file=/var/lib/rancher/k3s/server/audit-policy.yaml
     - audit-log-path=/var/lib/rancher/k3s/server/logs/audit.log
     - audit-log-maxage=7
     - audit-log-maxbackup=3
     - audit-log-maxsize=100
   ```
3. `systemctl restart k3s`; verify with `tail -f` on the audit log.

**Narrow audit policy:**

```yaml
apiVersion: audit.k8s.io/v1
kind: Policy
omitStages: ["RequestReceived"]
rules:
  - level: None            # drop noisy reads
    verbs: ["get","list","watch"]
    resources:
      - group: ""
        resources: ["events","endpoints","nodes","nodes/status","pods/status"]
  - level: None
    users: ["system:kube-proxy","system:apiserver"]
  - level: None
    userGroups: ["system:nodes"]
    verbs: ["get","list","watch"]
  - level: Metadata        # who touched secrets (never log bodies)
    resources:
      - group: ""
        resources: ["secrets","configmaps","serviceaccounts/token"]
  - level: Metadata        # exec / attach / port-forward
    resources:
      - group: ""
        resources: ["pods/exec","pods/attach","pods/portforward"]
  - level: RequestResponse # RBAC changes with bodies
    resources:
      - group: "rbac.authorization.k8s.io"
  - level: Metadata        # catch-all for writes
    verbs: ["create","update","patch","delete"]
```

| Alert | Rule idea | Severity |
|---|---|---|
| PodExecInto | `{job="k3s-audit"} \| json \| objectRef_subresource="exec"`, excluding admin user and Coder/Headlamp SAs | warning |
| SecretReadByUnexpectedSA | `resource="secrets", verb=~"get\|list"` by users not on allowlist (argocd, sealed-secrets, cert-manager, ...) | critical |
| ClusterRoleBindingChange | `resource=~"clusterrolebindings\|rolebindings", verb=~"create\|update\|patch"` by anyone other than argocd | critical |
| AnonymousAccess | `user_username="system:anonymous"` with `code<400` | critical |
| RepeatedForbidden | > 20 `403` responses in 5m from one user | warning |
| AuditLogGoneSilent | `absent_over_time({job="k3s-audit"}[30m])` (manual drift guard) | warning |

Optional later: `infra/system-upgrade` Plans could apply the node config automatically.

### Phase 4 - Kyverno

**Install (Pattern A2):** `charts/kyverno/Chart.yaml` wrapping upstream, `infra/kyverno/environments/homelab/homelab.yaml`, ArgoCD Application (infra project) with `ServerSideApply=true`, Kargo project, and `render-homelab` entry. Webhook `failurePolicy: Ignore` for non-critical policies so a Kyverno outage cannot block the cluster. Initially exclude `kube-system`, `kyverno`, `argocd`, `longhorn-system`. Policies live in a small chart (e.g. `charts/kyverno-policies`) so they are versioned and rendered through Kargo.

**Policies** (start all in `Audit`; flip to `Enforce` after reviewing PolicyReports):

1. **Disallow `latest` / untagged images:**
   ```yaml
   apiVersion: kyverno.io/v1
   kind: ClusterPolicy
   metadata:
     name: disallow-latest-tag
   spec:
     validationFailureAction: Audit   # -> Enforce after review
     background: true
     rules:
       - name: require-image-tag
         match:
           any:
             - resources: { kinds: [Pod] }
         validate:
           message: "Images must have an explicit tag or digest."
           pattern:
             spec:
               containers:
                 - image: "*:*"
               =(initContainers):
                 - image: "*:*"
       - name: no-latest-tag
         match:
           any:
             - resources: { kinds: [Pod] }
         validate:
           message: "The ':latest' tag is not allowed."
           pattern:
             spec:
               containers:
                 - image: "!*:latest"
               =(initContainers):
                 - image: "!*:latest"
   ```
2. **Restrict registries** to those in use (`ghcr.io/kdwils`, `lscr.io`, `docker.io`, `quay.io`, `registry.k8s.io`, ...). Build the list from what is deployed.
3. **Disallow privileged, hostPath, hostNetwork, hostPID.** Allow-list exceptions (Alloy `/var/log`, Longhorn, MetalLB, Tailscale, Plex if needed).
4. **Require resource limits** (warn only; VPA in use).
5. **Require `runAsNonRoot` / `readOnlyRootFilesystem`** (audit only; hardening backlog).
6. **Disable default ServiceAccount token automount** (optional).

| Alert | Rule | Severity |
|---|---|---|
| KyvernoPolicyFailAudit | `increase(kyverno_policy_results_total{rule_result="fail", policy_validation_mode="audit"}[1h]) > 0` | info |
| KyvernoAdmissionBlocked | `increase(kyverno_admission_requests_total{request_allowed="false"}[10m]) > 0` | warning |
| KyvernoDown | `up{job=~".*kyverno.*"} == 0` for 5m | critical |
| ArgoCDAppDegradedAfterBlock | ArgoCD app Degraded following a Kyverno block | warning |

Note: Kargo renders manifests to `homelab`, so a violation surfaces at ArgoCD sync, not PR time. Optionally run `kyverno apply`/`kyverno test` against rendered output in CI so a `latest` tag fails the PR.

### Phase 5 - Cilium evaluation (Falco intentionally skipped)

Cilium is not required for Phases 0-4.

**Value:** NetworkPolicy enforcement with deny logging, Hubble flow logs/metrics (drops to Prometheus, flows to Loki), `CiliumNetworkPolicy` FQDN rules (e.g. media pods may only reach specific hostnames), identity-based policy. Tetragon is an optional later add-on for runtime visibility.

**Fit:** all kernels are well above Cilium's eBPF requirements; images are multi-arch (arm64 + amd64). Currently embedded flannel (no DaemonSet); kube-vip (API VIP) and MetalLB (L2) are in use. Envoy Gateway is ingress, so Cilium Gateway/Ingress is not needed.

**Risks / decisions:**
1. Changing the CNI on live k3s is disruptive: per node set `flannel-backend: none` and `disable-network-policy: true`, install Cilium, restart. Manual node step; use a window. Workers first, control planes one at a time. Cilium migration mode (per-node cutover) is safer but more complex.
2. Keep MetalLB initially; do not also replace it with Cilium L2/LB IPAM in the same change.
3. kube-vip only handles the API VIP and should be unaffected.
4. `kubeProxyReplacement: false` for the first pass.
5. Plex relies on source-address behavior (`X-Forwarded-For`, LAN classified via `192.168.0.0/24,10.42.0.0/16`). Re-test SNAT after the switch.
6. Test Tailscale operator and Envoy Gateway datapaths.
7. Agent uses ~150-300Mi per node (matters on the Pis); operator replicas = 1.
8. Rollback: keep old k3s config; flannel can be re-enabled but pods need recreating.

**Steps:**
1. Write a migration runbook (per-node config, order, verification checklist).
2. Inventory pods using `hostNetwork`/`hostPort` (most likely to break).
3. Install Cilium as Pattern A2 chart (`charts/cilium`, `infra/cilium`), Hubble enabled.
4. Roll out NetworkPolicies in Cilium policy audit mode first, then enforce (default-deny egress for `media` and `apps` with allows for DNS, gateway, CNPG, known upstreams).

| Alert | Rule idea |
|---|---|
| UnexpectedEgressDrop | `increase(hubble_drop_total{reason="POLICY_DENIED"}[10m]) > 0` |
| NewExternalDestination | Hubble flows from media/apps pods to a destination unseen in 7d (via Loki) |
| CiliumAgentDown | `up{job="cilium-agent"} == 0` |
| CiliumEndpointNotReady | `cilium_endpoint_state{endpoint_state!="ready"} > 0` for 10m |

## Suggested PR order

1. Alertmanager + receiver + Loki ruler (Phase 0)
2. Alloy: journald, Blocky parsing, first rule group (Phase 1)
3. Kyverno install + `disallow-latest-tag` (Audit), then registry allow-list (Phase 4)
4. ~~Auth-event rules (Phase 2)~~ skipped for now
5. Audit runbook + policy in repo, manual node rollout, Alloy file source + rules (Phase 3)
6. Flip Kyverno policies to Enforce after ~1 week of clean reports
7. Cilium runbook, install, and NetworkPolicies (Phase 5)

## Open questions

- Alertmanager receiver: ntfy, Discord, or Telegram?
- Is a GitHub webhook source for `homelab` branch pushes worth the effort?
- Cilium: proceed past evaluation, and in what maintenance window?
