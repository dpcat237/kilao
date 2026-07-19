{{- define "edge-routes.labels" -}}
app.kubernetes.io/name: edge-routes
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: edge
app.kubernetes.io/part-of: kilao
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}
