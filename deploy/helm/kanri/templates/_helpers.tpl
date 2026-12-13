{{- define "kanri.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "kanri.fullname" -}}
{{- printf "%s-%s" .Release.Name (include "kanri.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "kanri.labels" -}}
app.kubernetes.io/name: {{ include "kanri.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}
