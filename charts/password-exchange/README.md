# password-exchange

Securely share passwords and files through one-time links.

The chart is published as an OCI artifact at
`oci://ghcr.io/anthony-bible/charts/password-exchange`, one version per release tag
(`vX.Y.Z` publishes chart `X.Y.Z`). Replace `X.Y.Z` below with a released version.

- [Requirements](#requirements-for-every-install)
- [Install](#install)
- [Demo install](#demo-install-not-for-production)
- [Secrets](#secrets)
- [Your own Postgres](#your-own-postgres)
- [Your own RabbitMQ and SMTP](#your-own-rabbitmq-and-smtp)
- [Slack bot](#slack-bot)
- [Upgrading](#upgrading)
- [`helm test`](#helm-test)
- [Verifying the signature](#verifying-the-signature)
- [Installing from source](#installing-from-source)
- [Values](#values)

## Requirements for every install

- **HTTPS.** `config.baseUrl` is required and must be `https://host[:port]` with no path.
  Decrypt links are always built with `https://`, and the browser needs a secure origin.
  The chart provides no TLS: terminate it in an ingress or load balancer in front of the
  web Service. `ingress.enabled` is off by default.
- **Credentials**, in a Secret you manage or one the chart creates. See [Secrets](#secrets).
- **A Postgres database**: yours (`database.external`, or `cloudSqlProxy`) or the demo subchart.
- **For email**, a RabbitMQ broker and an SMTP server. Or set `notifications.enabled=false`,
  and no email is offered or sent (requests that ask for a notification get a 400).

## Install

See every value, then install with your own file:

```bash
helm show values oci://ghcr.io/anthony-bible/charts/password-exchange --version X.Y.Z

helm install pwx oci://ghcr.io/anthony-bible/charts/password-exchange \
  --version X.Y.Z --namespace password-exchange --create-namespace -f my-values.yaml
```

Without an ingress you can reach the pages with a port-forward (`helm install` prints the
command). The links the app generates still point at `config.baseUrl`.

## Demo install (not for production)

The optional subcharts run a single Postgres and a single RabbitMQ next to the app. They
have no high availability and no backups, the broker loses queued messages when its pod
is replaced, and the RabbitMQ subchart writes its login into a ConfigMap. The broker needs a
user (not `guest`), a password and an Erlang cookie; the chart generates none. The passwords
below are placeholders, and they end up in the Helm release history.

```yaml
# demo-values.yaml
config:
  baseUrl: https://pw.example.com
postgresql:
  enabled: true
  settings:
    superuserPassword:
      value: change-me-superuser
  userDatabase:
    user:
      value: pwx
    password:
      value: change-me-database
rabbitmqsubchart:
  enabled: true
  authentication:
    user:
      value: pwx
    password:
      value: change-me-broker
    erlangCookie:
      value: change-me-cookie
email:
  smtp:
    host: smtp.example.com
    from: no-reply@example.com
secrets:
  values:
    PASSWORDEXCHANGE_EMAILUSER: smtp-user
    PASSWORDEXCHANGE_EMAILPASS: change-me-smtp
```

```bash
helm install pwx oci://ghcr.io/anthony-bible/charts/password-exchange \
  --version X.Y.Z -f demo-values.yaml
```

No SMTP server? Set `notifications.enabled: false` and drop `rabbitmqsubchart`, `email`
and `secrets`.

The demo Postgres keeps its data in a 1Gi PersistentVolumeClaim, which `helm uninstall`
leaves behind.

## Secrets

Set `secrets.existingSecret` to a Secret you manage. Otherwise the chart creates one from
`secrets.values`, which is meant for demos and CI because Helm stores it in the release
history. With a chart-created Secret, rendering fails and names any required key that is
missing.

| Key | Needed for |
| --- | --- |
| `PASSWORDEXCHANGE_DBUSER`, `PASSWORDEXCHANGE_DBPASS` | database (unless `database.external.existingSecret` or the demo Postgres supplies them) |
| `PASSWORDEXCHANGE_RABUSER`, `PASSWORDEXCHANGE_RABPASS` | notifications (unless `rabbitmq.external.existingSecret` or the demo broker supplies them) |
| `PASSWORDEXCHANGE_EMAILUSER`, `PASSWORDEXCHANGE_EMAILPASS` | notifications (unless `email.smtp.existingSecret` supplies them) |
| `PASSWORDEXCHANGE_OBJECTSTORAGEACCESSKEY`, `PASSWORDEXCHANGE_OBJECTSTORAGESECRETKEY` | file uploads (`objectStorage.enabled`) |
| `PASSWORDEXCHANGE_TURNSTILE_SECRET` | optional captcha; without it the captcha is off. The key name is `config.turnstileSecretKey` |
| `SLACK_SIGNING_SECRET`, `SLACK_CLIENT_ID`, `SLACK_CLIENT_SECRET` | Slack bot (unless `slackbot.slack.existingSecret` supplies them) |

Host names, ports and other connection settings for the database, RabbitMQ and SMTP can also
be read from your Secret: leave the value empty and name the key in the matching
`existingSecretKeys`. The object storage endpoint and bucket cannot.

The RabbitMQ user and password go into a URL unescaped, so avoid `@ : / ? # %` in them.

Pods do not restart when the contents of a Secret you manage change. After rotating a
credential:

```bash
kubectl rollout restart deploy -n password-exchange -l app.kubernetes.io/instance=pwx
```

## Your own Postgres

```bash
kubectl create secret generic pwx-db -n password-exchange \
  --from-literal=username=pwx --from-literal=password='...'
```

```yaml
database:
  external:
    host: postgres.example.internal
    port: 5432               # default
    name: passwordexchange   # default
    sslmode: require         # default: disable
    existingSecret: pwx-db   # keys: username, password
```

Other key names go in `database.external.existingSecretKeys.user` and `.password`. The host,
port, name and sslmode can also come from that Secret (or from `secrets.existingSecret`):
leave the value empty and name the key in `existingSecretKeys`.

`sslmode: require` encrypts without verifying the server certificate. `verify-ca` and
`verify-full` need a CA file that the chart does not mount.

### Cloud SQL

`cloudSqlProxy.enabled` with `cloudSqlProxy.instanceConnectionName` adds the Cloud SQL Auth
Proxy as a native sidecar (Kubernetes 1.29 or newer). `database.external` host, port and
sslmode are then ignored.

### Migrations

`database.migrations.mode` is `hook` by default: a Job migrates the schema on install and
upgrade. `startup` makes the database service migrate when it starts, and `none` leaves it
to you. Use `startup` if you render with `helm template`.

The Job runs before the install, except with the demo Postgres, or with `cloudSqlProxy`
and the chart's ServiceAccount: then it runs after, because it needs what the install
creates. Two consequences:

- When you turn either of those on for an existing release, do that upgrade with
  `database.migrations.mode=startup`. This is a precaution that has not been reproduced.
- Argo CD runs a `pre-upgrade` hook before syncing, including on the first sync. In the two
  cases above, use `startup`, or set `argocd.argoproj.io/hook: PostSync` in
  `database.migrations.job.annotations`.

## Your own RabbitMQ and SMTP

```bash
kubectl create secret generic pwx-mq -n password-exchange \
  --from-literal=username=pwx --from-literal=password='...'
kubectl create secret generic pwx-smtp -n password-exchange \
  --from-literal=user=smtp-user --from-literal=pass='...'
```

```yaml
rabbitmq:
  external:
    host: rabbitmq.example.internal
    port: 5672                   # default
    queueName: password-exchange # default
    existingSecret: pwx-mq       # keys: username, password
email:
  smtp:
    host: smtp.example.com
    port: 587                    # default
    from: no-reply@example.com
    existingSecret: pwx-smtp     # keys: user, pass
```

If you already have a queue, keep its name. Releases sharing a broker need different
queue names. An empty broker host fails; the web service starts and stays ready while the
broker is unreachable, but notifications requested during an outage are lost.

`reminder.enabled` adds a CronJob that reminds recipients about unread messages. It needs
notifications, and `reminder.interval` sets the hours between reminders.

## Slack bot

```yaml
slackbot:
  enabled: true
  siteUrl: https://pw.example.com
  slack:
    existingSecret: pwx-slack   # keys: SLACK_SIGNING_SECRET, SLACK_CLIENT_ID, SLACK_CLIENT_SECRET
```

- One Slack app means one slackbot: enable it in one release only.
- The chart's Ingress routes only the web service. Expose the slackbot Service
  (`<release>-password-exchange-slackbot`, or `<release>-slackbot` when the release name
  contains the chart name) with your own ingress. Its routes are `/slack/events`,
  `/slack/install` and `/slack/oauth_redirect`.
- It stores OAuth tokens in the same database as the app unless
  `slackbot.database.existingSecret` describes another. Default keys there:
  `PASSWORDEXCHANGE_DBDRIVER`, `PASSWORDEXCHANGE_DBHOST`, `PASSWORDEXCHANGE_DBPORT`,
  `OAUTHDB_USER`, `OAUTHDB_PASSWORD`, `OAUTHDB_NAME`, `OAUTHDB_POOL_SIZE`,
  `OAUTHDB_MAX_OVERFLOW`.
- To use another release's services, set both `slackbot.encryptionService` (host without a
  port) and `slackbot.databaseService` (`host:port`), using that release's Service names
  (including any `service.name` overrides).

## Upgrading

```bash
helm upgrade pwx oci://ghcr.io/anthony-bible/charts/password-exchange \
  --version X.Y.Z --namespace password-exchange -f my-values.yaml
```

- Compare `helm show values` between your version and the new one.
- See [Migrations](#migrations) before turning on the demo Postgres or `cloudSqlProxy`.
- A Deployment's selector cannot change. If you take over an existing install, set
  `<component>.deployment.selectorLabels` to the labels it already uses, and the
  `deployment.name` and `service.name` overrides to keep its names.

## `helm test`

`helm test pwx` runs browser tests in Chromium and Firefox.

- **They create and read real messages** in the configured database. No email is sent or
  checked.
- **They currently fail with `notifications.enabled=false`**, because some of them drive the
  email form. Set `tests.e2e.enabled=false` for such an install.
- Set `tests.e2e.baseUrl` to your public URL, served with a publicly trusted certificate.
  The default, the in-cluster web Service, is plain HTTP, where most of them fail.
- `tests.e2e.bypassHeader.existingSecret` names a Secret with `E2E_BYPASS_HEADER_NAME` and
  `E2E_BYPASS_HEADER_VALUE`, which the browsers send as an extra request header.
- If a service mesh injects a sidecar, the test pods may never complete. Turn injection off
  with `tests.e2e.podAnnotations`.
- With `tests.e2e.argocdHook` they run as Argo CD PostSync Jobs instead.

## Verifying the signature

Released charts are signed with [cosign](https://docs.sigstore.dev/) without a stored key,
by this repository's release workflow:

```bash
cosign verify ghcr.io/anthony-bible/charts/password-exchange:X.Y.Z \
  --certificate-identity https://github.com/Anthony-Bible/password-exchange/.github/workflows/chart.yml@refs/tags/vX.Y.Z \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Installing from source

```bash
helm repo add groundhog2k https://groundhog2k.github.io/helm-charts
helm dependency build charts/password-exchange
helm install pwx charts/password-exchange -f my-values.yaml --set image.tag=edge
```

The chart in git has placeholder version `0.0.0`, which has no image, so set the tag. The
same applies to `slackbot.image.tag`, `tests.e2e.chromium.image.tag` and
`tests.e2e.firefox.image.tag` if you use them.

This README is generated by [helm-docs](https://github.com/norwoodj/helm-docs) from
`README.md.gotmpl` and the `# --` comments in `values.yaml`. Edit those, not `README.md`.

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| https://groundhog2k.github.io/helm-charts | postgresql(postgres) | 1.6.10 |
| https://groundhog2k.github.io/helm-charts | rabbitmqsubchart(rabbitmq) | 2.3.11 |

## Values

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| cloudSqlProxy.enabled | bool | `false` | Run the Cloud SQL Auth Proxy as a native sidecar of every workload that reaches the database (Kubernetes 1.29+). database.external host, port and sslmode are then ignored. |
| cloudSqlProxy.extraArgs | list | `[]` | Extra proxy arguments, e.g. --private-ip, --auto-iam-authn. |
| cloudSqlProxy.image | string | `"gcr.io/cloud-sql-connectors/cloud-sql-proxy"` | Proxy image repository. |
| cloudSqlProxy.instanceConnectionName | string | `""` | project:region:instance. Required when enabled. |
| cloudSqlProxy.port | int | `5432` | Port the proxy listens on at 127.0.0.1. |
| cloudSqlProxy.resources | object | `{"limits":{"cpu":"100m","memory":"128Mi"},"requests":{"cpu":"10m","memory":"32Mi"}}` | Resources of the proxy sidecar. |
| cloudSqlProxy.resources.limits | object | `{"cpu":"100m","memory":"128Mi"}` | Resource limits of the proxy. |
| cloudSqlProxy.resources.limits.cpu | string | `"100m"` | CPU limit of the proxy. |
| cloudSqlProxy.resources.limits.memory | string | `"128Mi"` | Memory limit of the proxy. |
| cloudSqlProxy.resources.requests | object | `{"cpu":"10m","memory":"32Mi"}` | Resource requests of the proxy. |
| cloudSqlProxy.resources.requests.cpu | string | `"10m"` | CPU request of the proxy. |
| cloudSqlProxy.resources.requests.memory | string | `"32Mi"` | Memory request of the proxy. |
| cloudSqlProxy.tag | string | `"2.22.0"` | Proxy image tag. |
| config.baseUrl | string | `""` | Public URL, required. Must be `https://<host>[:port]` with no path: decrypt links are built as `https://<host>/`, so TLS has to terminate in front of the web Service. |
| config.defaultMaxViewCount | int | `0` | 0 keeps the application default (5 views). |
| config.fileUploadMaxSize | int | `0` | Bytes. 0 keeps the application default (100 MiB). |
| config.runningEnvironment | string | `"prod"` | Sets PASSWORDEXCHANGE_RUNNINGENVIRONMENT. |
| config.turnstileSecretKey | string | `"PASSWORDEXCHANGE_TURNSTILE_SECRET"` | Key in the Secret holding the Cloudflare Turnstile secret. A missing key leaves the captcha off. |
| database.affinity | object | `{}` | Affinity of the database pods. |
| database.annotations | object | `{}` | Annotations of the database Deployment, e.g. an Argo CD sync wave. |
| database.containerName | string | `""` | Container name. Defaults to the component name. |
| database.deployment.name | string | `""` | Deployment name override. |
| database.deployment.selectorLabels | object | `{}` | Replaces the Deployment's selector labels (immutable on a live Deployment) and adds them to the pods. |
| database.enabled | bool | `true` | Deploy database. |
| database.external.existingSecret | string | `""` | Secret holding the database user and password. Empty: they are read from secrets.existingSecret, or the chart's Secret. |
| database.external.existingSecretKeys.host | string | `""` | Key to read the host from when `host` is empty. |
| database.external.existingSecretKeys.name | string | `""` | Key to read the database name from when `name` is empty. Without it the default is used. |
| database.external.existingSecretKeys.password | string | `""` | Key of the password. Default: password with database.external.existingSecret, else PASSWORDEXCHANGE_DBPASS. |
| database.external.existingSecretKeys.port | string | `""` | Key to read the port from when `port` is empty. |
| database.external.existingSecretKeys.sslmode | string | `""` | Key to read sslmode from when `sslmode` is empty. |
| database.external.existingSecretKeys.user | string | `""` | Key of the user. Default: username with database.external.existingSecret, else PASSWORDEXCHANGE_DBUSER. |
| database.external.host | string | `""` | Host name of your Postgres. |
| database.external.name | string | `""` | Database name. Empty: passwordexchange. |
| database.external.port | string | `""` | Empty: 5432. Ignored with the postgresql subchart. |
| database.external.sslmode | string | `""` | disable, require, verify-ca or verify-full. Empty: disable. The verify modes need a CA file the chart does not mount. |
| database.maxOpenConns | int | `2` | Connection pool size of each database pod. |
| database.migrations.activeDeadlineSeconds | int | `300` | Time limit of the migration Job. |
| database.migrations.backoffLimit | int | `2` | backoffLimit of the migration Job. |
| database.migrations.job.annotations | object | `{}` | Annotations of the migration Job, e.g. argocd.argoproj.io/hook: PreSync. Use PostSync with the postgresql subchart, or with cloudSqlProxy and the chart's ServiceAccount. |
| database.migrations.job.podAnnotations | object | `{}` | Added to database.podAnnotations on the Job's pod. |
| database.migrations.mode | string | `"hook"` | hook: a Job runs on install and upgrade. startup: the database service migrates when it starts (use this with `helm template`). none: you run migrations. |
| database.nodeSelector | object | `{}` | Node selector of the database pods. |
| database.podAnnotations | object | `{}` | Extra annotations of the database pods. |
| database.podAntiAffinity | string | `"soft"` | soft, hard or none: keep replicas on different nodes. Ignored when affinity.podAntiAffinity is set. |
| database.podLabels | object | `{}` | Extra labels of the database pods. |
| database.replicaCount | int | `2` | Number of database pods. |
| database.resources | object | `{}` | Resources of the database container. |
| database.service.annotations | object | `{}` | Service annotations. |
| database.service.name | string | `""` | Service name override. |
| database.service.port | int | `50051` | Service port. |
| database.service.selectorLabels | object | `{}` | Replaces the Service's selector and adds these labels to the pods. |
| database.service.type | string | `"ClusterIP"` | ClusterIP, NodePort or LoadBalancer. |
| database.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| database.tolerations | list | `[]` | Tolerations of the database pods. |
| email.affinity | object | `{}` | Affinity of the email pods. |
| email.annotations | object | `{}` | Annotations of the email Deployment, e.g. an Argo CD sync wave. |
| email.containerName | string | `""` | Container name. Defaults to the component name. |
| email.deployment.name | string | `""` | Deployment name override. |
| email.deployment.selectorLabels | object | `{}` | Replaces the Deployment's selector labels (immutable on a live Deployment) and adds them to the pods. |
| email.nodeSelector | object | `{}` | Node selector of the email pods. |
| email.podAnnotations | object | `{}` | Extra annotations of the email pods. |
| email.podAntiAffinity | string | `"soft"` | soft, hard or none: keep replicas on different nodes. Ignored when affinity.podAntiAffinity is set. |
| email.podLabels | object | `{}` | Extra labels of the email pods. |
| email.replicaCount | int | `2` | Number of email pods. |
| email.resources | object | `{}` | Resources of the email container. |
| email.service.annotations | object | `{}` | Service annotations. |
| email.service.name | string | `""` | Service name override. |
| email.service.port | int | `80` | Service port. |
| email.service.selectorLabels | object | `{}` | Replaces the Service's selector and adds these labels to the pods. |
| email.service.type | string | `"ClusterIP"` | ClusterIP, NodePort or LoadBalancer. |
| email.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| email.smtp.existingSecret | string | `""` | Secret holding the SMTP user and password. Empty: they are read from secrets.existingSecret, or the chart's Secret. |
| email.smtp.existingSecretKeys.from | string | `""` | Key to read the sender address from when `from` is empty. |
| email.smtp.existingSecretKeys.host | string | `""` | Key to read the host from when `host` is empty. |
| email.smtp.existingSecretKeys.password | string | `""` | Key of the password. Default: pass with email.smtp.existingSecret, else PASSWORDEXCHANGE_EMAILPASS. |
| email.smtp.existingSecretKeys.port | string | `""` | Key to read the port from when `port` is empty. |
| email.smtp.existingSecretKeys.user | string | `""` | Key of the user. Default: user with email.smtp.existingSecret, else PASSWORDEXCHANGE_EMAILUSER. |
| email.smtp.from | string | `""` | Sender address. |
| email.smtp.host | string | `""` | Host name of your SMTP server. |
| email.smtp.port | string | `""` | Empty: 587. |
| email.tolerations | list | `[]` | Tolerations of the email pods. |
| encryption.affinity | object | `{}` | Affinity of the encryption pods. |
| encryption.annotations | object | `{}` | Annotations of the encryption Deployment, e.g. an Argo CD sync wave. |
| encryption.containerName | string | `""` | Container name. Defaults to the component name. |
| encryption.deployment.name | string | `""` | Deployment name override. |
| encryption.deployment.selectorLabels | object | `{}` | Replaces the Deployment's selector labels (immutable on a live Deployment) and adds them to the pods. |
| encryption.enabled | bool | `true` | Deploy encryption. |
| encryption.nodeSelector | object | `{}` | Node selector of the encryption pods. |
| encryption.podAnnotations | object | `{}` | Extra annotations of the encryption pods. |
| encryption.podAntiAffinity | string | `"soft"` | soft, hard or none: keep replicas on different nodes. Ignored when affinity.podAntiAffinity is set. |
| encryption.podLabels | object | `{}` | Extra labels of the encryption pods. |
| encryption.replicaCount | int | `2` | Number of encryption pods. |
| encryption.resources | object | `{}` | Resources of the encryption container. |
| encryption.service.annotations | object | `{}` | Service annotations. |
| encryption.service.name | string | `""` | Service name override. |
| encryption.service.port | int | `50051` | Service port. |
| encryption.service.selectorLabels | object | `{}` | Replaces the Service's selector and adds these labels to the pods. |
| encryption.service.type | string | `"ClusterIP"` | ClusterIP, NodePort or LoadBalancer. |
| encryption.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| encryption.tolerations | list | `[]` | Tolerations of the encryption pods. |
| fullnameOverride | string | `""` | Replaces `<release>-<name>` as the prefix of resource names. |
| global.commonAnnotations | object | `{}` | Annotations added to every object's metadata (not to pods). |
| global.logLevel | string | `"info"` | Log level of the Go services. |
| global.podAnnotations | object | `{}` | Annotations added to every pod, test pods included, e.g. a service mesh injection annotation. |
| global.podLabels | object | `{}` | Labels added to every pod. Selector labels win on a clash. |
| image.digest | string | `""` | "sha256:...". Wins over tag when set. |
| image.pullPolicy | string | `"IfNotPresent"` | Pull policy of the app image. |
| image.repository | string | `"ghcr.io/anthony-bible/password-exchange"` | App image repository, shared by every Go service. |
| image.tag | string | `""` | Defaults to the chart's appVersion. |
| imagePullSecrets | list | `[]` | Pull secrets added to every pod. |
| ingress.annotations | object | `{}` | Ingress annotations. |
| ingress.className | string | `""` | ingressClassName of the Ingress. |
| ingress.enabled | bool | `false` | Expose web through an Ingress. Off by default: bring your own or port-forward. |
| ingress.hosts | list | `[]` | Host names. Empty means the host of config.baseUrl. |
| ingress.tls | list | `[]` | Ingress TLS entries, as in a Kubernetes Ingress. |
| nameOverride | string | `""` | Replaces the chart name in resource names and in app.kubernetes.io/name. |
| notifications.enabled | bool | `true` | Email notifications. false: the email service is not deployed, web gets no RabbitMQ settings, and neither a broker nor SMTP is needed. |
| objectStorage.bucket | string | `""` | Bucket name. Cannot be read from a Secret. |
| objectStorage.enabled | bool | `false` | Enable file uploads. Needs an endpoint and a bucket, and the two PASSWORDEXCHANGE_OBJECTSTORAGE* keys in the Secret. |
| objectStorage.endpoint | string | `""` | S3-compatible endpoint. Cannot be read from a Secret. |
| objectStorage.useSSL | bool | `true` | Use TLS to reach the object storage. |
| postgresql.enabled | bool | `false` | Demo Postgres (groundhog2k/postgres). Not for production. |
| postgresql.settings.superuserPassword.value | string | `""` | Required with the demo Postgres. The chart generates no passwords. |
| postgresql.storage.requestedSize | string | `"1Gi"` | PersistentVolumeClaim size. `helm uninstall` leaves the claim behind. |
| postgresql.userDatabase.name.value | string | `"passwordexchange"` | Name of the demo database. |
| postgresql.userDatabase.password.value | string | `""` | Required with the demo Postgres: the app user's password. |
| postgresql.userDatabase.user.value | string | `""` | Required with the demo Postgres: the app user. |
| rabbitmq.external.existingSecret | string | `""` | Secret holding the broker user and password. Empty: they are read from secrets.existingSecret, or the chart's Secret. |
| rabbitmq.external.existingSecretKeys.host | string | `""` | Key to read the host from when `host` is empty. |
| rabbitmq.external.existingSecretKeys.password | string | `""` | Key of the password. Default: password with rabbitmq.external.existingSecret, else PASSWORDEXCHANGE_RABPASS. |
| rabbitmq.external.existingSecretKeys.port | string | `""` | Key to read the port from when `port` is empty. |
| rabbitmq.external.existingSecretKeys.queueName | string | `""` | Key to read the queue name from when `queueName` is empty. Without it the default is used. |
| rabbitmq.external.existingSecretKeys.user | string | `""` | Key of the user. Default: username with rabbitmq.external.existingSecret, else PASSWORDEXCHANGE_RABUSER. |
| rabbitmq.external.host | string | `""` | Host name of your RabbitMQ. An empty broker host fails. |
| rabbitmq.external.port | string | `""` | Empty: 5672. |
| rabbitmq.external.queueName | string | `""` | Empty: password-exchange. Give releases sharing a broker different names. |
| rabbitmqsubchart.authentication.erlangCookie.value | string | `""` | Required with the demo broker. |
| rabbitmqsubchart.authentication.password.value | string | `""` | Required with the demo broker. The subchart writes the login into a ConfigMap. Avoid @ : / ? # %. |
| rabbitmqsubchart.authentication.user.value | string | `""` | Required with the demo broker. Must not be guest. Avoid @ : / ? # %. |
| rabbitmqsubchart.enabled | bool | `false` | Demo RabbitMQ (groundhog2k/rabbitmq): one replica, no persistence. Not for production. |
| rabbitmqsubchart.nameOverride | string | `"rabbitmq"` | Name part of the demo broker resources. |
| reminder.affinity | object | `{}` | Affinity of the reminder pods. |
| reminder.annotations | object | `{}` | Annotations of the reminder CronJob, e.g. an Argo CD sync wave. |
| reminder.checkAfterHours | int | `24` | Hours before the first reminder. |
| reminder.concurrencyPolicy | string | `"Forbid"` | CronJob concurrencyPolicy. |
| reminder.configMap.name | string | `""` | ConfigMap name. Set to keep the name of an existing install. |
| reminder.containerName | string | `""` | Container name. Defaults to the component name. |
| reminder.cronJob.name | string | `""` | CronJob name. Set to keep the name of an existing install. |
| reminder.dbMaxOpenConns | int | `1` | Database connection pool size of the reminder. |
| reminder.enabled | bool | `false` | CronJob that emails recipients about unread messages. Needs notifications.enabled. |
| reminder.failedJobsHistoryLimit | int | `3` | CronJob failedJobsHistoryLimit. |
| reminder.interval | int | `24` | Hours between reminders. Takes effect through the reminder ConfigMap. |
| reminder.maxReminders | int | `3` | Most reminders sent per message. |
| reminder.nodeSelector | object | `{}` | Node selector of the reminder pods. |
| reminder.podAnnotations | object | `{}` | Extra annotations of the reminder pods. |
| reminder.podLabels | object | `{}` | Extra labels of the reminder pods. |
| reminder.resources | object | `{"limits":{"cpu":"100m","memory":"128Mi"},"requests":{"cpu":"50m","memory":"64Mi"}}` | Resources of the reminder container. |
| reminder.resources.limits | object | `{"cpu":"100m","memory":"128Mi"}` | Resource limits of the reminder. |
| reminder.resources.limits.cpu | string | `"100m"` | CPU limit of the reminder. |
| reminder.resources.limits.memory | string | `"128Mi"` | Memory limit of the reminder. |
| reminder.resources.requests | object | `{"cpu":"50m","memory":"64Mi"}` | Resource requests of the reminder. |
| reminder.resources.requests.cpu | string | `"50m"` | CPU request of the reminder. |
| reminder.resources.requests.memory | string | `"64Mi"` | Memory request of the reminder. |
| reminder.schedule | string | `"*/10 * * * *"` | Cron schedule. |
| reminder.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| reminder.startingDeadlineSeconds | int | `300` | CronJob startingDeadlineSeconds. |
| reminder.successfulJobsHistoryLimit | int | `1` | CronJob successfulJobsHistoryLimit. |
| reminder.tolerations | list | `[]` | Tolerations of the reminder pods. |
| reminder.ttlSecondsAfterFinished | int | `21600` | Seconds a finished Job is kept. |
| secrets.create | bool | `true` | Without existingSecret, create a Secret from `values`. |
| secrets.existingSecret | string | `""` | Name of a Secret you manage. Nothing is created then. Pods are not restarted when its contents change: run `kubectl rollout restart` after rotating a credential. |
| secrets.values | object | `{}` | Keys and string values of the created Secret. For demos and CI only: they end up in the Helm release history. RabbitMQ user and password go into a URL unescaped, so avoid @ : / ? # %. Values must be strings: quote numeric ones, or use --set-string. |
| serviceAccount.annotations | object | `{}` | ServiceAccount annotations, e.g. a cloud workload identity annotation. |
| serviceAccount.create | bool | `true` | Create a ServiceAccount for the workloads. |
| serviceAccount.name | string | `""` | Defaults to the release prefix when created, otherwise to "default". |
| slackbot.affinity | object | `{}` | Affinity of the slackbot pods. |
| slackbot.annotations | object | `{}` | Annotations of the slackbot Deployment, e.g. an Argo CD sync wave. |
| slackbot.containerName | string | `""` | Container name. Defaults to the component name. |
| slackbot.database.existingSecret | string | `""` | Secret describing the Slack OAuth database. When set, the bot takes nothing from `database`. Empty: the database service's settings and credentials. |
| slackbot.database.existingSecretKeys.driver | string | `""` | Key in slackbot.database.existingSecret. Empty: PASSWORDEXCHANGE_DBDRIVER. |
| slackbot.database.existingSecretKeys.host | string | `""` | Key in slackbot.database.existingSecret. Empty: PASSWORDEXCHANGE_DBHOST. |
| slackbot.database.existingSecretKeys.maxOverflow | string | `""` | Key in slackbot.database.existingSecret. Empty: OAUTHDB_MAX_OVERFLOW. |
| slackbot.database.existingSecretKeys.name | string | `""` | Key in slackbot.database.existingSecret. Empty: OAUTHDB_NAME. |
| slackbot.database.existingSecretKeys.password | string | `""` | Key in slackbot.database.existingSecret. Empty: OAUTHDB_PASSWORD. |
| slackbot.database.existingSecretKeys.poolSize | string | `""` | Key in slackbot.database.existingSecret. Empty: OAUTHDB_POOL_SIZE. |
| slackbot.database.existingSecretKeys.port | string | `""` | Key in slackbot.database.existingSecret. Empty: PASSWORDEXCHANGE_DBPORT. |
| slackbot.database.existingSecretKeys.sslmode | string | `""` | Key in slackbot.database.existingSecret. Read only when named. |
| slackbot.database.existingSecretKeys.user | string | `""` | Key in slackbot.database.existingSecret. Empty: OAUTHDB_USER. |
| slackbot.database.host | string | `""` | OAuth database host; a value set here wins. With cloudSqlProxy it defaults to the proxy. |
| slackbot.database.maxOverflow | string | `""` | Extra connections per pod. Empty without existingSecret: the bot's default (0). |
| slackbot.database.name | string | `""` | OAuth database name; a value set here wins. |
| slackbot.database.poolSize | string | `""` | Connections per pod. Empty without existingSecret: the bot's default (1). |
| slackbot.database.port | string | `""` | OAuth database port; a value set here wins. With cloudSqlProxy it defaults to the proxy. |
| slackbot.database.sslmode | string | `""` | OAUTHDB_SSLMODE: disable, require, verify-ca or verify-full. |
| slackbot.databaseService | string | `""` | Database service as host:port. Empty: this release's. |
| slackbot.deployment.name | string | `""` | Deployment name override. |
| slackbot.deployment.selectorLabels | object | `{}` | Replaces the Deployment's selector labels (immutable on a live Deployment) and adds them to the pods. |
| slackbot.enabled | bool | `false` | Deploy the Slack bot. One Slack app means one slackbot: enable it in one release only. |
| slackbot.encryptionService | string | `""` | Encryption service host name without a port (the bot always uses 50051). Empty: this release's. Set both addresses to use another release's services. |
| slackbot.image.digest | string | `""` | "sha256:...". Wins over tag when set. |
| slackbot.image.pullPolicy | string | `"IfNotPresent"` | Pull policy of the Slack bot image. |
| slackbot.image.repository | string | `"ghcr.io/anthony-bible/password-exchange-slackbot"` | Slack bot image repository. |
| slackbot.image.tag | string | `""` | Defaults to the chart's appVersion. |
| slackbot.nodeSelector | object | `{}` | Node selector of the slackbot pods. |
| slackbot.podAnnotations | object | `{}` | Extra annotations of the slackbot pods. |
| slackbot.podAntiAffinity | string | `"soft"` | soft, hard or none: keep replicas on different nodes. Ignored when affinity.podAntiAffinity is set. |
| slackbot.podLabels | object | `{}` | Extra labels of the slackbot pods. |
| slackbot.replicaCount | int | `2` | Number of slackbot pods. |
| slackbot.resources | object | `{}` | Resources of the slackbot container. |
| slackbot.service.annotations | object | `{}` | Service annotations. |
| slackbot.service.name | string | `""` | Service name override. |
| slackbot.service.port | int | `80` | Service port. |
| slackbot.service.selectorLabels | object | `{}` | Replaces the Service's selector and adds these labels to the pods. |
| slackbot.service.type | string | `"ClusterIP"` | ClusterIP, NodePort or LoadBalancer. |
| slackbot.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| slackbot.siteUrl | string | `""` | Public URL the bot builds decrypt links from, required with the bot, e.g. https://pw.example.com |
| slackbot.slack.existingSecret | string | `""` | Secret with the Slack app's credentials. Empty: they are read from secrets.existingSecret, or the chart's Secret. |
| slackbot.slack.existingSecretKeys.clientId | string | `""` | Empty: SLACK_CLIENT_ID. |
| slackbot.slack.existingSecretKeys.clientSecret | string | `""` | Empty: SLACK_CLIENT_SECRET. |
| slackbot.slack.existingSecretKeys.signingSecret | string | `""` | Empty: SLACK_SIGNING_SECRET. |
| slackbot.tolerations | list | `[]` | Tolerations of the slackbot pods. |
| tests.e2e.argocdHook | bool | `false` | Render Argo CD PostSync Jobs instead of `helm test` Pods. |
| tests.e2e.baseUrl | string | `""` | URL the browsers open. Empty: the in-cluster web Service. Most specs follow the generated `https://<config.baseUrl host>/` link, so that must be reachable too. |
| tests.e2e.bypassHeader.existingSecret | string | `""` | Secret with E2E_BYPASS_HEADER_NAME and E2E_BYPASS_HEADER_VALUE, sent as an extra request header. Empty: none. |
| tests.e2e.chromium.image.digest | string | `""` | "sha256:...". Wins over tag when set. |
| tests.e2e.chromium.image.repository | string | `"ghcr.io/anthony-bible/password-exchange-e2e"` | chromium test image repository. |
| tests.e2e.chromium.image.tag | string | `""` | Defaults to the chart's appVersion. |
| tests.e2e.chromium.name | string | `""` | Name of the chromium test pod. Empty: `<release prefix>-e2e-chromium`. |
| tests.e2e.enabled | bool | `true` | Browser tests run by `helm test`. They create and read real messages in the target database; no email is sent or checked. |
| tests.e2e.firefox.image.digest | string | `""` | "sha256:...". Wins over tag when set. |
| tests.e2e.firefox.image.repository | string | `"ghcr.io/anthony-bible/password-exchange-e2e-firefox"` | firefox test image repository. |
| tests.e2e.firefox.image.tag | string | `""` | Defaults to the chart's appVersion. |
| tests.e2e.firefox.name | string | `""` | Name of the firefox test pod. Empty: `<release prefix>-e2e-firefox`. |
| tests.e2e.podAnnotations | object | `{}` | Annotations of the test pods. |
| tests.e2e.resources | object | `{"limits":{"cpu":"1000m","memory":"2Gi"},"requests":{"cpu":"250m","memory":"512Mi"}}` | Resources of each test pod. |
| tests.e2e.resources.limits | object | `{"cpu":"1000m","memory":"2Gi"}` | Resource limits of the test pod. |
| tests.e2e.resources.limits.cpu | string | `"1000m"` | CPU limit of the test pod. |
| tests.e2e.resources.limits.memory | string | `"2Gi"` | Memory limit of the test pod. |
| tests.e2e.resources.requests | object | `{"cpu":"250m","memory":"512Mi"}` | Resource requests of the test pod. |
| tests.e2e.resources.requests.cpu | string | `"250m"` | CPU request of the test pod. |
| tests.e2e.resources.requests.memory | string | `"512Mi"` | Memory request of the test pod. |
| web.affinity | object | `{}` | Affinity of the web pods. |
| web.annotations | object | `{}` | Annotations of the web Deployment, e.g. an Argo CD sync wave. |
| web.containerName | string | `""` | Container name. Defaults to the component name. |
| web.deployment.name | string | `""` | Deployment name override. |
| web.deployment.selectorLabels | object | `{}` | Replaces the Deployment's selector labels (immutable on a live Deployment) and adds them to the pods. |
| web.enabled | bool | `true` | Deploy web. |
| web.nodeSelector | object | `{}` | Node selector of the web pods. |
| web.podAnnotations | object | `{}` | Extra annotations of the web pods. |
| web.podAntiAffinity | string | `"soft"` | soft, hard or none: keep replicas on different nodes. Ignored when affinity.podAntiAffinity is set. |
| web.podLabels | object | `{}` | Extra labels of the web pods. |
| web.replicaCount | int | `2` | Number of web pods. |
| web.resources | object | `{"limits":{"cpu":"500m","memory":"512Mi"},"requests":{"cpu":"10m","memory":"128Mi"}}` | Resources of the web container. |
| web.resources.limits | object | `{"cpu":"500m","memory":"512Mi"}` | Resource limits of the web. |
| web.resources.limits.cpu | string | `"500m"` | CPU limit of the web. |
| web.resources.limits.memory | string | `"512Mi"` | Memory limit of the web. |
| web.resources.requests | object | `{"cpu":"10m","memory":"128Mi"}` | Resource requests of the web. |
| web.resources.requests.cpu | string | `"10m"` | CPU request of the web. |
| web.resources.requests.memory | string | `"128Mi"` | Memory request of the web. |
| web.service.annotations | object | `{"prometheus.io/path":"/metrics","prometheus.io/port":"8080","prometheus.io/scrape":"true"}` | Service annotations. Set a key to null to remove it. |
| web.service.name | string | `""` | Service name override. |
| web.service.port | int | `80` | Service port. Cannot be 8080, which the metrics port uses. |
| web.service.selectorLabels | object | `{}` | Replaces the Service's selector and adds these labels to the pods. |
| web.service.type | string | `"ClusterIP"` | ClusterIP, NodePort or LoadBalancer. |
| web.serviceAccountName | string | `""` | Defaults to the chart's ServiceAccount. |
| web.tolerations | list | `[]` | Tolerations of the web pods. |
