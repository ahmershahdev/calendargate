{{- define "calendargate.name" -}}
{{- printf "%s-calendargate" .Release.Name | trunc 44 | trimSuffix "-" -}}
{{- end -}}

{{- define "calendargate.labels" -}}
app.kubernetes.io/name: calendargate
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
