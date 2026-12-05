{{/*
Expand the name of the chart.
*/}}
{{- define "kargo-projects.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "kargo-projects.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "kargo-projects.labels" -}}
helm.sh/chart: {{ include "kargo-projects.chart" . }}
{{ include "kargo-projects.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "kargo-projects.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kargo-projects.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Return true if a chart repoURL is OCI.
*/}}
{{- define "kargo-projects.isOCI" -}}
{{- if hasPrefix "oci://" . }}
true
{{- end }}
{{- end }}
