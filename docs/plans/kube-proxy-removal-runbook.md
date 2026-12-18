# Runbook: remove kube-proxy (k3s) after Cilium KPR

Phase 2, step 2 of `docs/plans/cilium-features-plan.md`. Do this only after the KPR PR (`kubeProxyReplacement: true`) is synced and verified. k3s config lives on the nodes, not in this repo, so this is a manual, node-by-node change. It is a planned maintenance, not an instant revert.

SSH: `ssh m1@m1`, `m2@m2`, `m3@m3`, `w1@w1`, `w2@w2`. m1-m3 have passwordless sudo; **w1/w2 ask for a sudo password** (run those steps interactively).

## 0. Preconditions (all must hold)

- [ ] `kubectl -n argocd get app cilium` is Synced/Healthy; all 5 agents Running, 0 recent restarts.
- [ ] Every agent: `kubectl -n kube-system exec ds/cilium -c cilium-agent -- cilium-dbg status | grep KubeProxyReplacement` shows `True` (check each pod, not just one).
- [ ] `cilium-dbg service list` is populated and includes `192.168.0.21`, `192.168.0.249`.
- [ ] `cilium connectivity test` passes (creates a temporary namespace).
- [ ] etcd healthy, 3/3 members (`sudo k3s etcd-snapshot save --name pre-kpr-$(hostname)` on each server first).
- [ ] All Argo apps Synced/Healthy, Longhorn volumes healthy.
- [ ] Off-peak window. Do NOT restart Plex or Blocky as part of this (required anti-affinity, only w1/w2 schedulable, `maxSurge: 0`).
- [ ] Baseline recorded: `dig @192.168.0.21 kyledev.co`, `curl -sk https://192.168.0.249 -o /dev/null -w '%{http_code}'`, Plex local playback, Tailscale gateway path.

## 1. Per-node procedure

Order: **workers first (w1, then w2), then servers m3, m2, m1.** Servers one at a time; keep etcd quorum (2 of 3). Gate every node on the checks in step 2 before touching the next.

On the node:

```bash
sudo cp -a /etc/rancher/k3s/config.yaml /etc/rancher/k3s/config.yaml.pre-kpr
echo 'disable-kube-proxy: true' | sudo tee -a /etc/rancher/k3s/config.yaml   # servers
# workers: agent config; same key, file may not exist yet:
#   echo 'disable-kube-proxy: true' | sudo tee -a /etc/rancher/k3s/config.yaml
sudo systemctl restart k3s          # servers   (k3s-agent on w1/w2)
```

`disable-kube-proxy` is a server/agent flag in current k3s; for agents confirm k3s honours it with `sudo journalctl -u k3s-agent | grep -i kube-proxy` after restart. If an agent still starts kube-proxy, move on only after confirming the flag name for the installed version (`k3s agent --help | grep -i proxy`).

Then clear the stale kube-proxy iptables rules. **Reboot the node (preferred, one at a time)**:

```bash
sudo reboot
```

Do not use `kube-proxy --cleanup`-style manual iptables deletes as the fix.

## 2. Gate after each node

```bash
kubectl get node <n>                                   # Ready
kubectl -n kube-system get pod -l k8s-app=cilium -o wide | grep <n>   # 1/1, restarts not climbing
ssh <n>@<n> 'sudo iptables-save | grep -c KUBE-SVC'    # expect ~0 after reboot
ssh <n>@<n> 'sudo pgrep -a kube-proxy || echo none'
```

Plus: `dig @192.168.0.21 kyledev.co`, gateway curl (`192.168.0.249`), `kubectl get pods -A | grep -v -E 'Running|Completed'` empty, Longhorn volumes healthy, Argo apps healthy. On servers also `sudo k3s kubectl get --raw /readyz` and etcd member health.

## 3. Final verification

- `iptables-save | grep -c KUBE-` is ~0 on every node.
- NodePorts and LoadBalancer IPs reachable: `192.168.0.21` (Blocky, `Local`), `192.168.0.249` (gateway), Tailscale gateway path, Plex local playback.
- `cilium-dbg service list` stable; Hubble dashboards show no drop spike.
- Update this doc and the plan checklist; note in `AGENTS.md` that kube-proxy is replaced.

## 4. Rollback (per node, planned maintenance)

1. Remove `disable-kube-proxy: true` (restore `config.yaml.pre-kpr`).
2. `sudo systemctl restart k3s` (or `k3s-agent`), then reboot the node.
3. If needed, PR `kubeProxyReplacement: false`. Cilium and kube-proxy coexist, so do the k3s side first.

## Known risks

- API access: agents use `k8sServiceHost: 192.168.0.20` (kube-vip VIP). The VIP blipped once (operator lost its lease at 20:03 on 2026-12-17). Confirm it is stable before starting; kube-vip, not kube-proxy, serves it.
- `externalTrafficPolicy: Cluster` services (`homelab-gateway-metallb`) do not preserve client IPs under KPR without DSR (Phase 4).
- Blocky `192.168.0.21` is LAN DNS: expect a brief blip; keep a fallback resolver on devices.
