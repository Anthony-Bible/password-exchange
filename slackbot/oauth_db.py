"""Engine construction for the Slack OAuth installation/state stores.

The backing database is Postgres (via psycopg 3). PASSWORDEXCHANGE_DBDRIVER may
be unset or "postgres"; any other value is rejected with a ValueError.
PASSWORDEXCHANGE_DBHOST and PASSWORDEXCHANGE_DBPORT (default 5432) locate the
server, and credentials come from the OAUTHDB_* variables. OAUTHDB_SSLMODE may be
disable, require, verify-ca or verify-full; when unset or empty the URL carries no
sslmode and libpq's own default applies. verify-ca and verify-full also need a CA
file: point PGSSLROOTCERT at one (libpq does not use the system store by default).
Pool size is capped by
OAUTHDB_POOL_SIZE (default 1) and OAUTHDB_MAX_OVERFLOW (default 0).
"""
from sqlalchemy import create_engine
from sqlalchemy.engine import URL, Engine

DEFAULT_DRIVER = "postgres"
DEFAULT_POSTGRES_PORT = 5432
# The Postgres instance is shared with sre-bible and has ~19 usable
# connections in total (#568), so each pod holds one unless overridden.
DEFAULT_POOL_SIZE = 1
DEFAULT_MAX_OVERFLOW = 0
SSL_MODES = ("disable", "require", "verify-ca", "verify-full")


def _port(raw, variable) -> int:
    try:
        return int(raw)
    except ValueError:
        raise ValueError("invalid port %r in %s (expected an integer)" % (raw, variable)) from None


def _ssl_query(env) -> dict:
    mode = env.get("OAUTHDB_SSLMODE")
    if not mode:
        return {}
    if mode not in SSL_MODES:
        raise ValueError(
            "unsupported OAUTHDB_SSLMODE %r (expected one of %s, or unset)" % (mode, ", ".join(SSL_MODES))
        )
    return {"sslmode": mode}


def _postgres_url(env, **credentials) -> URL:
    return URL.create(
        "postgresql+psycopg",
        host=env.get("PASSWORDEXCHANGE_DBHOST"),
        port=_port(env.get("PASSWORDEXCHANGE_DBPORT") or DEFAULT_POSTGRES_PORT, "PASSWORDEXCHANGE_DBPORT"),
        query=_ssl_query(env),
        **credentials,
    )


def _int_env(env, variable, default, minimum) -> int:
    raw = env.get(variable)
    if raw is None or raw == "":
        return default
    try:
        value = int(raw)
    except ValueError:
        value = None
    if value is None or value < minimum:
        raise ValueError("invalid %s %r (expected an integer >= %d)" % (variable, raw, minimum))
    return value


_URL_BUILDERS = {"postgres": _postgres_url}


def build_url(env) -> URL:
    driver = env.get("PASSWORDEXCHANGE_DBDRIVER") or DEFAULT_DRIVER
    try:
        builder = _URL_BUILDERS[driver]
    except KeyError:
        raise ValueError(
            "unsupported PASSWORDEXCHANGE_DBDRIVER %r (expected 'postgres' or unset)" % driver
        ) from None
    return builder(
        env,
        username=env.get("OAUTHDB_USER"),
        password=env.get("OAUTHDB_PASSWORD"),
        database=env.get("OAUTHDB_NAME"),
    )


def make_engine(env) -> Engine:
    return create_engine(
        build_url(env),
        pool_pre_ping=True,
        pool_size=_int_env(env, "OAUTHDB_POOL_SIZE", DEFAULT_POOL_SIZE, 1),
        max_overflow=_int_env(env, "OAUTHDB_MAX_OVERFLOW", DEFAULT_MAX_OVERFLOW, 0),
        pool_recycle=1800,
    )
