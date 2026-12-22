{{/* Chart name, overridable with nameOverride. */}}
{{- define "password-exchange.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Release scoped base name. 52 characters leaves room for "-encryption". */}}
{{- define "password-exchange.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 52 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 52 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 52 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/* Labels for object metadata. Never put these on pods: they change with each release. */}}
{{- define "password-exchange.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" | quote }}
app.kubernetes.io/name: {{ include "password-exchange.name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
{{- end }}

{{/* Renders a map as "key: "value"" lines. Arg: a dict. */}}
{{- define "password-exchange.stringMap" -}}
{{- range $key, $value := . }}
{{ $key }}: {{ $value | toString | quote }}
{{- end }}
{{- end }}

{{/*
The helpers below take (dict "root" $ "component" "web").

Default selector labels of a component.
*/}}
{{- define "password-exchange.componentSelector" -}}
app.kubernetes.io/name: {{ include "password-exchange.name" .root | quote }}
app.kubernetes.io/instance: {{ .root.Release.Name | quote }}
app.kubernetes.io/component: {{ .component | quote }}
{{- end }}

{{/* Deployment spec.selector.matchLabels: the override replaces the default. */}}
{{- define "password-exchange.deploymentSelector" -}}
{{- $override := (index .root.Values .component).deployment.selectorLabels }}
{{- if $override }}
{{- include "password-exchange.stringMap" $override | trim }}
{{- else }}
{{- include "password-exchange.componentSelector" . }}
{{- end }}
{{- end }}

{{/* Service spec.selector: the override replaces the default. */}}
{{- define "password-exchange.serviceSelector" -}}
{{- $override := (index .root.Values .component).service.selectorLabels }}
{{- if $override }}
{{- include "password-exchange.stringMap" $override | trim }}
{{- else }}
{{- include "password-exchange.componentSelector" . }}
{{- end }}
{{- end }}

{{- define "password-exchange.deploymentName" -}}
{{- (index .root.Values .component).deployment.name | default (printf "%s-%s" (include "password-exchange.fullname" .root) .component) }}
{{- end }}

{{- define "password-exchange.serviceName" -}}
{{- (index .root.Values .component).service.name | default (printf "%s-%s" (include "password-exchange.fullname" .root) .component) }}
{{- end }}

{{- define "password-exchange.image" -}}
{{- with .Values.image }}
{{- if .digest }}
{{- printf "%s@%s" .repository .digest }}
{{- else }}
{{- printf "%s:%s" .repository (.tag | default $.Chart.AppVersion) }}
{{- end }}
{{- end }}
{{- end }}

{{- define "password-exchange.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- .Values.serviceAccount.name | default (include "password-exchange.fullname" .) }}
{{- else }}
{{- .Values.serviceAccount.name | default "default" }}
{{- end }}
{{- end }}

{{/* The Secret every credential is read from. */}}
{{- define "password-exchange.secretName" -}}
{{- .Values.secrets.existingSecret | default (include "password-exchange.fullname" .) }}
{{- end }}

{{/* The bare hostname (and port) of config.baseUrl. The app adds https:// itself. */}}
{{- define "password-exchange.host" -}}
{{- .Values.config.baseUrl | trimPrefix "https://" | trimSuffix "/" }}
{{- end }}

{{/* A plain env var. Args: (list "NAME_WITHOUT_PREFIX" value). */}}
{{- define "password-exchange.env" }}
- name: PASSWORDEXCHANGE_{{ index . 0 }}
  value: {{ index . 1 | toString | quote }}
{{- end }}

{{/*
An env var read from one Secret key.
Args: (dict "name" "NAME_WITHOUT_PREFIX" "secretName" s "key" k "optional" bool).
key defaults to the full env var name.
*/}}
{{- define "password-exchange.secretEnv" }}
- name: PASSWORDEXCHANGE_{{ .name }}
  valueFrom:
    secretKeyRef:
      name: {{ .secretName | quote }}
      key: {{ .key | default (printf "PASSWORDEXCHANGE_%s" .name) | quote }}
      {{- if .optional }}
      optional: true
      {{- end }}
{{- end }}

{{/* Env shared by every service. */}}
{{- define "password-exchange.commonEnv" }}
{{- include "password-exchange.env" (list "RUNNINGENVIRONMENT" .Values.config.runningEnvironment) }}
{{- include "password-exchange.env" (list "LOGLEVEL" .Values.global.logLevel) }}
{{- end }}

{{/* RabbitMQ settings, used by the publisher (web) and the consumer (email). */}}
{{- define "password-exchange.rabbitmqEnv" }}
{{- $secretName := include "password-exchange.secretName" . }}
{{- with .Values.rabbitmq.external }}
{{- include "password-exchange.env" (list "RABHOST" .host) }}
{{- include "password-exchange.env" (list "RABPORT" (int64 .port)) }}
{{- include "password-exchange.secretEnv" (dict "name" "RABUSER" "secretName" $secretName) }}
{{- include "password-exchange.secretEnv" (dict "name" "RABPASS" "secretName" $secretName) }}
{{- include "password-exchange.env" (list "RABQNAME" (.queueName | default (include "password-exchange.fullname" $))) }}
{{- end }}
{{- end }}

{{/*
A component Deployment.
Args: (dict "root" $ "component" name "env" yaml "ports" list "liveness" dict "readiness" dict).
*/}}
{{- define "password-exchange.deployment" -}}
{{- $root := .root }}
{{- $c := index $root.Values .component }}
{{- $selector := include "password-exchange.deploymentSelector" . | fromYaml }}
{{- $componentLabels := include "password-exchange.componentSelector" . | fromYaml }}
{{- $metaLabels := merge (dict) $selector $componentLabels (include "password-exchange.labels" $root | fromYaml) }}
{{- $podLabels := merge (dict) (deepCopy $selector) (include "password-exchange.serviceSelector" . | fromYaml) $componentLabels (deepCopy ($c.podLabels | default dict)) (deepCopy ($root.Values.global.podLabels | default dict)) }}
{{- $annotations := merge (dict) (deepCopy ($c.annotations | default dict)) (deepCopy ($root.Values.global.commonAnnotations | default dict)) }}
{{- /* Checksums roll the pods when configuration or chart managed secret values change. */}}
{{- $checksums := dict "checksum/config" (.env | sha256sum) }}
{{- if not $root.Values.secrets.existingSecret }}
{{- $secretValues := dict }}
{{- range (.env | fromYamlArray) }}
{{- if .valueFrom }}
{{- $key := .valueFrom.secretKeyRef.key }}
{{- $_ := set $secretValues $key (index ($root.Values.secrets.values | default dict) $key | default "") }}
{{- end }}
{{- end }}
{{- if $secretValues }}
{{- $_ := set $checksums "checksum/secret" (toJson $secretValues | sha256sum) }}
{{- end }}
{{- end }}
{{- $podAnnotations := merge $checksums (deepCopy ($c.podAnnotations | default dict)) (deepCopy ($root.Values.global.podAnnotations | default dict)) }}
{{- $affinity := deepCopy ($c.affinity | default dict) }}
{{- if not (or (eq $c.podAntiAffinity "none") (hasKey $affinity "podAntiAffinity")) }}
{{- $term := dict "topologyKey" "kubernetes.io/hostname" "labelSelector" (dict "matchLabels" $selector) }}
{{- if eq $c.podAntiAffinity "hard" }}
{{- $_ := set $affinity "podAntiAffinity" (dict "requiredDuringSchedulingIgnoredDuringExecution" (list $term)) }}
{{- else }}
{{- $_ := set $affinity "podAntiAffinity" (dict "preferredDuringSchedulingIgnoredDuringExecution" (list (dict "weight" 100 "podAffinityTerm" $term))) }}
{{- end }}
{{- end }}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "password-exchange.deploymentName" . }}
  labels:
    {{- include "password-exchange.stringMap" $metaLabels | trim | nindent 4 }}
  {{- with $annotations }}
  annotations:
    {{- include "password-exchange.stringMap" . | trim | nindent 4 }}
  {{- end }}
spec:
  replicas: {{ int $c.replicaCount }}
  selector:
    matchLabels:
      {{- include "password-exchange.stringMap" $selector | trim | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "password-exchange.stringMap" $podLabels | trim | nindent 8 }}
      annotations:
        {{- include "password-exchange.stringMap" $podAnnotations | trim | nindent 8 }}
    spec:
      serviceAccountName: {{ $c.serviceAccountName | default (include "password-exchange.serviceAccountName" $root) }}
      {{- with $root.Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ $c.containerName | default .component }}
          image: {{ include "password-exchange.image" $root | quote }}
          imagePullPolicy: {{ $root.Values.image.pullPolicy }}
          args: [{{ .component | quote }}]
          env:
            {{- .env | trim | nindent 12 }}
          ports:
            {{- toYaml .ports | nindent 12 }}
          livenessProbe:
            {{- toYaml .liveness | nindent 12 }}
          readinessProbe:
            {{- toYaml .readiness | nindent 12 }}
          {{- with $c.resources }}
          resources:
            {{- toYaml . | nindent 12 }}
          {{- end }}
      {{- with $affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $c.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $c.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}

{{/* Probe timing, the same for every service. Args: the probe handler, e.g. (dict "grpc" ...). */}}
{{- define "password-exchange.liveness" -}}
{{- merge (dict "initialDelaySeconds" 30 "periodSeconds" 30 "timeoutSeconds" 5 "failureThreshold" 3) . | toYaml }}
{{- end }}

{{- define "password-exchange.readiness" -}}
{{- merge (dict "initialDelaySeconds" 5 "periodSeconds" 10 "timeoutSeconds" 3 "failureThreshold" 3) . | toYaml }}
{{- end }}

{{/* A component Service. Args: (dict "root" $ "component" name "ports" list). */}}
{{- define "password-exchange.service" -}}
{{- $root := .root }}
{{- $c := index $root.Values .component }}
{{- $selector := include "password-exchange.serviceSelector" . | fromYaml }}
{{- $metaLabels := merge (dict) (deepCopy $selector) (include "password-exchange.componentSelector" . | fromYaml) (include "password-exchange.labels" $root | fromYaml) }}
{{- $annotations := merge (dict) (deepCopy ($c.service.annotations | default dict)) (deepCopy ($root.Values.global.commonAnnotations | default dict)) }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "password-exchange.serviceName" . }}
  labels:
    {{- include "password-exchange.stringMap" $metaLabels | trim | nindent 4 }}
  {{- with $annotations }}
  annotations:
    {{- include "password-exchange.stringMap" . | trim | nindent 4 }}
  {{- end }}
spec:
  type: {{ $c.service.type }}
  selector:
    {{- include "password-exchange.stringMap" $selector | trim | nindent 4 }}
  ports:
    {{- toYaml .ports | nindent 4 }}
{{- end }}
