{{/*
Common spec fields. Usage: include "kp.common" (dict "root" $ "policy" .Values.policies.x)
*/}}
{{- define "kp.common" -}}
failurePolicy: {{ .root.Values.failurePolicy }}
validationActions:
  {{- toYaml .policy.actions | nindent 2 }}
matchConstraints:
  resourceRules:
    - apiGroups: [""]
      apiVersions: ["v1"]
      operations: ["CREATE", "UPDATE"]
      resources: ["pods"]
  namespaceSelector:
    matchExpressions:
      - key: kubernetes.io/metadata.name
        operator: NotIn
        values:
          {{- toYaml (concat .root.Values.excludedNamespaces (.policy.extraExcludedNamespaces | default list)) | nindent 10 }}
variables:
  - name: allContainers
    expression: >-
      object.spec.containers + (has(object.spec.initContainers) ? object.spec.initContainers : [])
{{- end -}}
