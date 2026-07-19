{{- define "payment-svc.labels" -}}
app.kubernetes.io/name: payment-svc
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: payment
app.kubernetes.io/part-of: kilao
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "payment-svc.selectorLabels" -}}
app.kubernetes.io/name: payment-svc
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
