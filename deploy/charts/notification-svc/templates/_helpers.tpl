{{- define "notification-svc.labels" -}}
app.kubernetes.io/name: notification-svc
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: notification
app.kubernetes.io/part-of: kilao
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "notification-svc.selectorLabels" -}}
app.kubernetes.io/name: notification-svc
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
