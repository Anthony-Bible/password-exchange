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
{{- include "password-exchange.imageRef" (dict "root" . "image" .Values.image) }}
{{- end }}

{{/* repository@digest, else repository:tag. Args: (dict "root" $ "image" dict). */}}
{{- define "password-exchange.imageRef" -}}
{{- $version := .root.Chart.AppVersion }}
{{- with .image }}
{{- if .digest }}
{{- printf "%s@%s" .repository .digest }}
{{- else }}
{{- printf "%s:%s" .repository (.tag | default $version) }}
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
{{- include "password-exchange.keyEnv" (dict "name" (printf "PASSWORDEXCHANGE_%s" .name) "secretName" .secretName "key" (.key | default (printf "PASSWORDEXCHANGE_%s" .name)) "optional" .optional) }}
{{- end }}

{{/* Like secretEnv, with the env var's full name and a required key. */}}
{{- define "password-exchange.keyEnv" }}
- name: {{ .name }}
  valueFrom:
    secretKeyRef:
      name: {{ .secretName | quote }}
      key: {{ .key | quote }}
      {{- if .optional }}
      optional: true
      {{- end }}
{{- end }}

{{/* Env shared by every service. */}}
{{- define "password-exchange.commonEnv" }}
{{- include "password-exchange.env" (list "RUNNINGENVIRONMENT" .Values.config.runningEnvironment) }}
{{- include "password-exchange.env" (list "LOGLEVEL" .Values.global.logLevel) }}
{{- end }}

{{/*
A connection setting: the value when set, else the named key of a Secret you
manage, else the default.
Args: (dict "name" "NAME_WITHOUT_PREFIX" "value" v "key" k "secretName" s "default" d).
*/}}
{{- define "password-exchange.setting" }}
{{- if not (or (kindIs "invalid" .value) (eq (toString .value) "")) }}
{{- include "password-exchange.env" (list .name .value) }}
{{- else if .key }}
{{- if not .secretName }}
{{- fail (printf "Reading PASSWORDEXCHANGE_%s from key %q needs an existing Secret: set secrets.existingSecret (or the existingSecret of database.external, rabbitmq.external or email.smtp)" .name .key) }}
{{- end }}
{{- include "password-exchange.secretEnv" (dict "name" .name "secretName" .secretName "key" .key) }}
{{- else }}
{{- include "password-exchange.env" (list .name .default) }}
{{- end }}
{{- end }}

{{/* Service name of the demo broker, mirroring the subchart's fullname rule. */}}
{{- define "password-exchange.rabbitmqsubchart.fullname" -}}
{{- $v := .Values.rabbitmqsubchart }}
{{- if $v.fullnameOverride }}
{{- $v.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := $v.nameOverride | default "rabbitmqsubchart" }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/* "true" when the app connects to the demo broker. */}}
{{- define "password-exchange.rabbitmq.usesSubchart" -}}
{{- $e := .Values.rabbitmq.external }}
{{- if and .Values.rabbitmqsubchart.enabled (not $e.host) (not ($e.existingSecretKeys | default dict).host) }}true{{- end }}
{{- end }}

{{/* The Secret the chart creates to hand the demo broker's login to the app. */}}
{{- define "password-exchange.rabbitmq.demoSecretName" -}}
{{- printf "%s-rabbitmq" (include "password-exchange.fullname" .) }}
{{- end }}

{{/* Without a login the subchart's broker accepts guest/guest from anywhere. */}}
{{- define "password-exchange.validateRabbitmqSubchart" }}
{{- $a := .Values.rabbitmqsubchart.authentication | default dict }}
{{- $field := ternary "secretKey" "value" (not (empty $a.existingSecret)) }}
{{- range $name := list "user" "password" "erlangCookie" }}
{{- if not (get (get $a $name | default dict) $field) }}
{{- fail (printf "rabbitmqsubchart.authentication.%s.%s is required (the chart has no default login and generates none)" $name $field) }}
{{- end }}
{{- end }}
{{- if and (not $a.existingSecret) (eq (toString $a.user.value) "guest") }}
{{- fail "rabbitmqsubchart.authentication.user.value must not be guest" }}
{{- end }}
{{- end }}

{{/*
Where the broker user and password come from, as YAML: secret, userKey,
passwordKey, and chartManaged (the values are in secrets.values).
*/}}
{{- define "password-exchange.rabbitmq.credentials" -}}
{{- $e := .Values.rabbitmq.external }}
{{- $keys := $e.existingSecretKeys | default dict }}
{{- if $e.existingSecret }}
secret: {{ $e.existingSecret | quote }}
userKey: {{ $keys.user | default "username" | quote }}
passwordKey: {{ $keys.password | default "password" | quote }}
chartManaged: false
{{- else if include "password-exchange.rabbitmq.usesSubchart" . }}
{{- $a := .Values.rabbitmqsubchart.authentication }}
{{- if $a.existingSecret }}
secret: {{ $a.existingSecret | quote }}
userKey: {{ $a.user.secretKey | quote }}
passwordKey: {{ $a.password.secretKey | quote }}
{{- else }}
secret: {{ include "password-exchange.rabbitmq.demoSecretName" . | quote }}
userKey: "username"
passwordKey: "password"
{{- end }}
chartManaged: false
{{- else }}
secret: {{ include "password-exchange.secretName" . | quote }}
userKey: {{ $keys.user | default "PASSWORDEXCHANGE_RABUSER" | quote }}
passwordKey: {{ $keys.password | default "PASSWORDEXCHANGE_RABPASS" | quote }}
chartManaged: {{ not .Values.secrets.existingSecret }}
{{- end }}
{{- end }}

{{/* Where the SMTP user and password come from. Same shape as above. */}}
{{- define "password-exchange.smtp.credentials" -}}
{{- $s := .Values.email.smtp }}
{{- $keys := $s.existingSecretKeys | default dict }}
{{- if $s.existingSecret }}
secret: {{ $s.existingSecret | quote }}
userKey: {{ $keys.user | default "user" | quote }}
passwordKey: {{ $keys.password | default "pass" | quote }}
chartManaged: false
{{- else }}
secret: {{ include "password-exchange.secretName" . | quote }}
userKey: {{ $keys.user | default "PASSWORDEXCHANGE_EMAILUSER" | quote }}
passwordKey: {{ $keys.password | default "PASSWORDEXCHANGE_EMAILPASS" | quote }}
chartManaged: {{ not .Values.secrets.existingSecret }}
{{- end }}
{{- end }}

{{/* RabbitMQ settings, used by the publisher (web) and the consumer (email). */}}
{{- define "password-exchange.rabbitmqEnv" }}
{{- if .Values.rabbitmqsubchart.enabled }}
{{- include "password-exchange.validateRabbitmqSubchart" . }}
{{- end }}
{{- $e := .Values.rabbitmq.external }}
{{- $keys := $e.existingSecretKeys | default dict }}
{{- $settings := $e.existingSecret | default .Values.secrets.existingSecret }}
{{- $credentials := include "password-exchange.rabbitmq.credentials" . | fromYaml }}
{{- $host := $e.host }}
{{- $subchart := include "password-exchange.rabbitmq.usesSubchart" . }}
{{- if $subchart }}
{{- $host = include "password-exchange.rabbitmqsubchart.fullname" . }}
{{- else if not (or $host $keys.host) }}
{{- fail "rabbitmq.external.host is required with notifications.enabled (or name rabbitmq.external.existingSecretKeys.host, or enable rabbitmqsubchart)" }}
{{- end }}
{{- include "password-exchange.setting" (dict "name" "RABHOST" "value" $host "key" $keys.host "secretName" $settings "default" "") }}
{{- /* rabbitmq.external.port describes your broker, not the subchart's. */}}
{{- if $subchart }}
{{- include "password-exchange.env" (list "RABPORT" (dig "service" "amqp" "port" 5672 (.Values.rabbitmqsubchart | toJson | fromJson) | int)) }}
{{- else }}
{{- include "password-exchange.setting" (dict "name" "RABPORT" "value" $e.port "key" $keys.port "secretName" $settings "default" 5672) }}
{{- end }}
{{- include "password-exchange.secretEnv" (dict "name" "RABUSER" "secretName" $credentials.secret "key" $credentials.userKey) }}
{{- include "password-exchange.secretEnv" (dict "name" "RABPASS" "secretName" $credentials.secret "key" $credentials.passwordKey) }}
{{- include "password-exchange.setting" (dict "name" "RABQNAME" "value" $e.queueName "key" $keys.queueName "secretName" $settings "default" "password-exchange") }}
{{- end }}

{{/* Service name of the demo subchart, mirroring its own fullname rule. */}}
{{- define "password-exchange.postgresql.fullname" -}}
{{- $v := .Values.postgresql }}
{{- if $v.fullnameOverride }}
{{- $v.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := $v.nameOverride | default "postgresql" }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/* "true" when the app connects to the demo subchart. */}}
{{- define "password-exchange.database.usesSubchart" -}}
{{- $e := .Values.database.external }}
{{- if and .Values.postgresql.enabled (not .Values.cloudSqlProxy.enabled) (not $e.host) (not ($e.existingSecretKeys | default dict).host) }}true{{- end }}
{{- end }}

{{/*
Where the database user and password come from, as YAML: secret, userKey,
passwordKey, and chartManaged (the values are in secrets.values).
*/}}
{{- define "password-exchange.database.credentials" -}}
{{- $e := .Values.database.external }}
{{- $keys := $e.existingSecretKeys | default dict }}
{{- if $e.existingSecret }}
secret: {{ $e.existingSecret | quote }}
userKey: {{ $keys.user | default "username" | quote }}
passwordKey: {{ $keys.password | default "password" | quote }}
chartManaged: false
{{- else if include "password-exchange.database.usesSubchart" . }}
{{- $u := .Values.postgresql.userDatabase }}
secret: {{ $u.existingSecret | default (include "password-exchange.postgresql.fullname" .) | quote }}
userKey: {{ $u.user.secretKey | default "USERDB_USER" | quote }}
passwordKey: {{ $u.password.secretKey | default "USERDB_PASSWORD" | quote }}
chartManaged: false
{{- else }}
secret: {{ include "password-exchange.secretName" . | quote }}
userKey: {{ $keys.user | default "PASSWORDEXCHANGE_DBUSER" | quote }}
passwordKey: {{ $keys.password | default "PASSWORDEXCHANGE_DBPASS" | quote }}
chartManaged: {{ not .Values.secrets.existingSecret }}
{{- end }}
{{- end }}

{{/* The subchart starts without what the app needs unless these are set. */}}
{{- define "password-exchange.validatePostgresql" }}
{{- with .Values.postgresql }}
{{- if not (or .settings.existingSecret (.settings.superuserPassword).value) }}
{{- fail "postgresql.settings.superuserPassword.value is required (the chart generates no passwords)" }}
{{- end }}
{{- if not (or .userDatabase.existingSecret (and (.userDatabase.user).value (.userDatabase.password).value)) }}
{{- fail "postgresql.userDatabase.user.value and postgresql.userDatabase.password.value are required (the chart generates no passwords)" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Database env, for every workload that talks to Postgres.
Args: (dict "root" $ "maxOpenConns" n), plus optional "credentialsSecret" to read
the user and password from another Secret.
*/}}
{{- define "password-exchange.dbEnv" }}
{{- $root := .root }}
{{- $e := $root.Values.database.external }}
{{- $keys := $e.existingSecretKeys | default dict }}
{{- $settings := $e.existingSecret | default $root.Values.secrets.existingSecret }}
{{- $credentials := include "password-exchange.database.credentials" $root | fromYaml }}
{{- $secretName := .credentialsSecret | default $credentials.secret }}
{{- $subchart := include "password-exchange.database.usesSubchart" $root }}
{{- if $root.Values.postgresql.enabled }}
{{- include "password-exchange.validatePostgresql" $root }}
{{- end }}
{{- include "password-exchange.env" (list "DBDRIVER" "postgres") }}
{{- if $root.Values.cloudSqlProxy.enabled }}
{{- include "password-exchange.env" (list "DBHOST" "127.0.0.1") }}
{{- include "password-exchange.env" (list "DBPORT" (int64 $root.Values.cloudSqlProxy.port)) }}
{{- include "password-exchange.env" (list "DBSSLMODE" "disable") }}
{{- else }}
{{- $host := $e.host }}
{{- $port := 5432 }}
{{- if $subchart }}
{{- $host = include "password-exchange.postgresql.fullname" $root }}
{{- $port = dig "service" "port" 5432 ($root.Values.postgresql | toJson | fromJson) | int }}
{{- end }}
{{- include "password-exchange.setting" (dict "name" "DBHOST" "value" $host "key" $keys.host "secretName" $settings "default" "") }}
{{- /* database.external.port describes your Postgres, not the subchart's. */}}
{{- if $subchart }}
{{- include "password-exchange.env" (list "DBPORT" $port) }}
{{- else }}
{{- include "password-exchange.setting" (dict "name" "DBPORT" "value" $e.port "key" $keys.port "secretName" $settings "default" $port) }}
{{- end }}
{{- include "password-exchange.setting" (dict "name" "DBSSLMODE" "value" $e.sslmode "key" $keys.sslmode "secretName" $settings "default" "disable") }}
{{- end }}
{{- include "password-exchange.secretEnv" (dict "name" "DBUSER" "secretName" $secretName "key" $credentials.userKey) }}
{{- include "password-exchange.secretEnv" (dict "name" "DBPASS" "secretName" $secretName "key" $credentials.passwordKey) }}
{{- $u := $root.Values.postgresql.userDatabase }}
{{- if and $subchart (not $e.name) (not $keys.name) $u.existingSecret }}
{{- include "password-exchange.secretEnv" (dict "name" "DBNAME" "secretName" $u.existingSecret "key" ($u.name.secretKey | default "POSTGRES_DB")) }}
{{- else }}
{{- $default := "passwordexchange" }}
{{- if $subchart }}
{{- $default = $u.name.value }}
{{- end }}
{{- include "password-exchange.setting" (dict "name" "DBNAME" "value" $e.name "key" $keys.name "secretName" $settings "default" $default) }}
{{- end }}
{{- include "password-exchange.env" (list "DBMAXOPENCONNS" (int64 .maxOpenConns)) }}
{{- end }}

{{/*
Cloud SQL Auth Proxy as a native sidecar, as one initContainers list item. It
starts before the app and does not keep a Job from completing.
*/}}
{{- define "password-exchange.cloudSqlProxy" -}}
{{- if not (semverCompare ">=1.29.0-0" .Capabilities.KubeVersion.Version) }}
{{- fail (printf "cloudSqlProxy.enabled needs Kubernetes 1.29 or newer for native sidecars, got %s" .Capabilities.KubeVersion.Version) }}
{{- end }}
{{- with .Values.cloudSqlProxy -}}
- name: cloud-sql-proxy
  image: {{ printf "%s:%s" .image .tag | quote }}
  restartPolicy: Always
  args:
    - --structured-logs
    - --port={{ int .port }}
    - --health-check
    - --http-address=0.0.0.0
    - --http-port=9801
    {{- range .extraArgs }}
    - {{ . | quote }}
    {{- end }}
    - {{ required "cloudSqlProxy.instanceConnectionName is required" .instanceConnectionName | quote }}
  startupProbe:
    httpGet:
      path: /startup
      port: 9801
    periodSeconds: 1
    failureThreshold: 60
  {{- with .resources }}
  resources:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  securityContext:
    runAsNonRoot: true
    allowPrivilegeEscalation: false
{{- end }}
{{- end }}

{{/*
"true" when the database workload runs under the chart's ServiceAccount, whether
by default or because database.serviceAccountName names it.
*/}}
{{- define "password-exchange.migrate.ownServiceAccount" -}}
{{- $name := .Values.database.serviceAccountName }}
{{- if or (not $name) (and .Values.serviceAccount.create (eq $name (include "password-exchange.serviceAccountName" .))) }}true{{- end }}
{{- end }}

{{/*
"true" when the migration Job needs something that only exists once the release
is installed: the subchart's Postgres, or the chart's ServiceAccount as the
proxy's identity.
*/}}
{{- define "password-exchange.migrate.postInstall" -}}
{{- if or (include "password-exchange.database.usesSubchart" .) (and .Values.cloudSqlProxy.enabled .Values.serviceAccount.create (include "password-exchange.migrate.ownServiceAccount" .)) }}true{{- end }}
{{- end }}

{{- define "password-exchange.migrate.hook" -}}
{{- eq (include "password-exchange.migrate.postInstall" .) "true" | ternary "post-install,pre-upgrade" "pre-install,pre-upgrade" }}
{{- end }}

{{/*
A component Deployment.
Args: (dict "root" $ "component" name "env" yaml "ports" list "liveness" dict "readiness" dict),
plus optional "initContainers" yaml, "image" and "pullPolicy".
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
{{- $chartSecret := include "password-exchange.secretName" $root }}
{{- range (.env | fromYamlArray) }}
{{- if and .valueFrom (eq (dig "valueFrom" "secretKeyRef" "name" "" .) $chartSecret) }}
{{- $key := .valueFrom.secretKeyRef.key }}
{{- $_ := set $secretValues $key (index ($root.Values.secrets.values | default dict) $key | default "") }}
{{- end }}
{{- end }}
{{- if $secretValues }}
{{- $_ := set $checksums "checksum/secret" (toJson $secretValues | sha256sum) }}
{{- end }}
{{- end }}
{{- if contains (printf "name: %q" (include "password-exchange.rabbitmq.demoSecretName" $root)) .env }}
{{- $_ := set $checksums "checksum/broker-secret" (toJson $root.Values.rabbitmqsubchart.authentication | sha256sum) }}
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
      {{- with .initContainers }}
      initContainers:
        {{- . | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ $c.containerName | default .component }}
          {{- /* Callers passing their own image also keep its entrypoint. */}}
          image: {{ .image | default (include "password-exchange.image" $root) | quote }}
          imagePullPolicy: {{ .pullPolicy | default $root.Values.image.pullPolicy }}
          {{- if not .image }}
          args: [{{ .component | quote }}]
          {{- end }}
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

{{/* The sender address, used by the email service and the reminder. */}}
{{- define "password-exchange.emailFromEnv" }}
{{- $smtp := .Values.email.smtp }}
{{- include "password-exchange.setting" (dict "name" "EMAILFROM" "value" $smtp.from "key" ($smtp.existingSecretKeys | default dict).from "secretName" ($smtp.existingSecret | default .Values.secrets.existingSecret) "default" "") }}
{{- end }}
