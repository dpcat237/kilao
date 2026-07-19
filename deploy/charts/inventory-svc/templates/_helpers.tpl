{{- define "inventory-svc.labels" -}}
app.kubernetes.io/name: inventory-svc
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: inventory
app.kubernetes.io/part-of: kilao
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "inventory-svc.selectorLabels" -}}
app.kubernetes.io/name: inventory-svc
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
