{{/* The slackbot's env. It is Python: only DB* and the addresses keep the prefix. */}}
{{- define "password-exchange.slackbot.env" }}
{{- $s := .Values.slackbot }}
{{- /* encryptionClient.py appends :50051 itself; database.py dials its value as is. */}}
{{- $encryption := $s.encryptionService }}
{{- if not $encryption }}
{{- if ne (int .Values.encryption.service.port) 50051 }}
{{- fail "slackbot always dials the encryption service on port 50051: keep encryption.service.port or set slackbot.encryptionService" }}
{{- end }}
{{- $encryption = include "password-exchange.serviceName" (dict "root" . "component" "encryption") }}
{{- end }}
{{- $database := $s.databaseService | default (printf "%s:%d" (include "password-exchange.serviceName" (dict "root" . "component" "database")) (int .Values.database.service.port)) }}
{{- include "password-exchange.env" (list "ENCRYPTIONSERVICE" $encryption) }}
{{- include "password-exchange.env" (list "DATABASESERVICE" $database) }}
{{- /* program.py concatenates "decrypt/..." onto this. */}}
{{- include "password-exchange.env" (list "HOST" (printf "%s/" (required "slackbot.siteUrl is required with slackbot.enabled, e.g. https://pw.example.com" $s.siteUrl | trimSuffix "/"))) }}
{{- include "password-exchange.slackbot.dbEnv" . }}
{{- $secretName := $s.slack.existingSecret | default (include "password-exchange.secretName" .) }}
{{- range $name, $key := include "password-exchange.slackbot.slackKeys" . | fromYaml }}
{{- include "password-exchange.keyEnv" (dict "name" $name "secretName" $secretName "key" $key) }}
{{- end }}
{{- end }}

{{/* Slack env var name to Secret key, as YAML. */}}
{{- define "password-exchange.slackbot.slackKeys" -}}
{{- $keys := .Values.slackbot.slack.existingSecretKeys | default dict }}
SLACK_SIGNING_SECRET: {{ $keys.signingSecret | default "SLACK_SIGNING_SECRET" | quote }}
SLACK_CLIENT_ID: {{ $keys.clientId | default "SLACK_CLIENT_ID" | quote }}
SLACK_CLIENT_SECRET: {{ $keys.clientSecret | default "SLACK_CLIENT_SECRET" | quote }}
{{- end }}

{{/*
A plain env var when value is set, else a key of secretName.
Args: (dict "name" "FULL_NAME" "value" v "secretName" s "key" k).
*/}}
{{- define "password-exchange.slackbot.setting" }}
{{- if not (or (kindIs "invalid" .value) (eq (toString .value) "")) }}
- name: {{ .name }}
  value: {{ .value | toString | quote }}
{{- else }}
{{- include "password-exchange.keyEnv" . }}
{{- end }}
{{- end }}

{{/*
The OAuth database. With slackbot.database.existingSecret everything comes from
that Secret, independently of the database service: one Slack app may belong to
another environment's database. Without it, the database service's settings.
*/}}
{{- define "password-exchange.slackbot.dbEnv" }}
{{- $db := .Values.slackbot.database }}
{{- $keys := $db.existingSecretKeys | default dict }}
{{- $secret := $db.existingSecret }}
{{- $proxy := .Values.cloudSqlProxy.enabled }}
{{- /* Explicit values win in both modes. */}}
{{- $set := dict }}
{{- range $name, $value := dict "PASSWORDEXCHANGE_DBHOST" $db.host "PASSWORDEXCHANGE_DBPORT" $db.port "OAUTHDB_NAME" $db.name "OAUTHDB_SSLMODE" $db.sslmode "OAUTHDB_POOL_SIZE" $db.poolSize "OAUTHDB_MAX_OVERFLOW" $db.maxOverflow }}
{{- if not (or (kindIs "invalid" $value) (eq (toString $value) "")) }}
{{- $_ := set $set $name (toString $value) }}
{{- end }}
{{- end }}
{{- if $secret }}
{{- include "password-exchange.keyEnv" (dict "name" "PASSWORDEXCHANGE_DBDRIVER" "secretName" $secret "key" ($keys.driver | default "PASSWORDEXCHANGE_DBDRIVER")) }}
{{- $host := $db.host }}
{{- $port := $db.port }}
{{- if $proxy }}
{{- $host = $host | default "127.0.0.1" }}
{{- $port = $port | default (int64 .Values.cloudSqlProxy.port) }}
{{- end }}
{{- include "password-exchange.slackbot.setting" (dict "name" "PASSWORDEXCHANGE_DBHOST" "value" $host "secretName" $secret "key" ($keys.host | default "PASSWORDEXCHANGE_DBHOST")) }}
{{- include "password-exchange.slackbot.setting" (dict "name" "PASSWORDEXCHANGE_DBPORT" "value" $port "secretName" $secret "key" ($keys.port | default "PASSWORDEXCHANGE_DBPORT")) }}
{{- include "password-exchange.keyEnv" (dict "name" "OAUTHDB_USER" "secretName" $secret "key" ($keys.user | default "OAUTHDB_USER")) }}
{{- include "password-exchange.keyEnv" (dict "name" "OAUTHDB_PASSWORD" "secretName" $secret "key" ($keys.password | default "OAUTHDB_PASSWORD")) }}
{{- include "password-exchange.slackbot.setting" (dict "name" "OAUTHDB_NAME" "value" $db.name "secretName" $secret "key" ($keys.name | default "OAUTHDB_NAME")) }}
{{- include "password-exchange.slackbot.setting" (dict "name" "OAUTHDB_POOL_SIZE" "value" $db.poolSize "secretName" $secret "key" ($keys.poolSize | default "OAUTHDB_POOL_SIZE")) }}
{{- include "password-exchange.slackbot.setting" (dict "name" "OAUTHDB_MAX_OVERFLOW" "value" $db.maxOverflow "secretName" $secret "key" ($keys.maxOverflow | default "OAUTHDB_MAX_OVERFLOW")) }}
{{- $sslmode := $db.sslmode }}
{{- if $proxy }}
{{- $sslmode = $sslmode | default "disable" }}
{{- end }}
{{- if or $sslmode $keys.sslmode }}
{{- include "password-exchange.slackbot.setting" (dict "name" "OAUTHDB_SSLMODE" "value" $sslmode "secretName" $secret "key" $keys.sslmode) }}
{{- end }}
{{- else }}
{{- $names := dict "PASSWORDEXCHANGE_DBUSER" "OAUTHDB_USER" "PASSWORDEXCHANGE_DBPASS" "OAUTHDB_PASSWORD" "PASSWORDEXCHANGE_DBNAME" "OAUTHDB_NAME" "PASSWORDEXCHANGE_DBSSLMODE" "OAUTHDB_SSLMODE" }}
{{- $env := list }}
{{- range include "password-exchange.dbEnv" (dict "root" . "maxOpenConns" 1) | fromYamlArray }}
{{- if ne .name "PASSWORDEXCHANGE_DBMAXOPENCONNS" }}
{{- $name := get $names .name | default .name }}
{{- if hasKey $set $name }}
{{- $env = append $env (dict "name" $name "value" (get $set $name)) }}
{{- $_ := unset $set $name }}
{{- else }}
{{- $env = append $env (set . "name" $name) }}
{{- end }}
{{- end }}
{{- end }}
{{- range $name, $value := $set }}
{{- $env = append $env (dict "name" $name "value" $value) }}
{{- end }}
{{- toYaml $env | nindent 0 }}
{{- end }}
{{- end }}
