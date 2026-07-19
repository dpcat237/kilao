{{- define "order-svc.labels" -}}
app.kubernetes.io/name: order-svc
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: order
app.kubernetes.io/part-of: kilao
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "order-svc.selectorLabels" -}}
app.kubernetes.io/name: order-svc
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
