"""Contract of oauth_db.build_url / make_engine (no database needed)."""
import pytest
from hypothesis import given, settings, strategies as st
from sqlalchemy.engine import URL, make_url

import oauth_db

# No NUL bytes, no lone surrogates; everything else (incl. @:/?#% and spaces).
text = st.text(
    alphabet=st.characters(blacklist_categories=("Cs",), blacklist_characters="\x00"),
    min_size=1,
    max_size=40,
)
hostname = st.from_regex(r"[a-z0-9]([a-z0-9.-]{0,30}[a-z0-9])?", fullmatch=True)
port = st.integers(min_value=1, max_value=65535)
# SQLAlchemy does not percent-encode the database segment when rendering a URL
# string, so "?" (the query delimiter) cannot survive a *string* round-trip.
# That is a SQLAlchemy limitation, not a build_url defect; the URL object itself
# must still carry any database name verbatim (see the *_object_* tests).
db_text = st.text(
    alphabet=st.characters(blacklist_categories=("Cs",), blacklist_characters="\x00?"),
    min_size=1,
    max_size=40,
)


def roundtrip(url: URL) -> URL:
    # SQLAlchemy 2.0 masks the password in str(url); render explicitly.
    return make_url(url.render_as_string(hide_password=False))


@settings(max_examples=200)
@given(user=text, password=text, db=db_text, host=hostname, p=port)
def test_postgres_url_roundtrips_arbitrary_credentials(user, password, db, host, p):
    env = {
        "PASSWORDEXCHANGE_DBDRIVER": "postgres",
        "OAUTHDB_USER": user,
        "OAUTHDB_PASSWORD": password,
        "OAUTHDB_NAME": db,
        "PASSWORDEXCHANGE_DBHOST": host,
        "PASSWORDEXCHANGE_DBPORT": str(p),
    }
    url = roundtrip(oauth_db.build_url(env))
    assert (url.username, url.password, url.host, url.port, url.database) == (
        user, password, host, p, db,
    )


BASE = {
    "OAUTHDB_USER": "u",
    "OAUTHDB_PASSWORD": "pw",
    "OAUTHDB_NAME": "d",
    "PASSWORDEXCHANGE_DBHOST": "db.internal",
}


def test_default_driver_is_postgres_via_psycopg3():
    url = oauth_db.build_url(dict(BASE))
    assert url.drivername == "postgresql+psycopg"
    assert (url.host, url.port) == ("db.internal", 5432)


@settings(max_examples=200)
@given(driver=st.text(min_size=1, max_size=20).filter(lambda d: d != "postgres"))
def test_any_driver_other_than_postgres_is_rejected(driver):
    with pytest.raises(ValueError, match="PASSWORDEXCHANGE_DBDRIVER") as excinfo:
        oauth_db.build_url({**BASE, "PASSWORDEXCHANGE_DBDRIVER": driver})
    assert "expected 'postgres'" in str(excinfo.value)


def test_postgres_uses_psycopg3_and_defaults_port_5432():
    url = oauth_db.build_url({**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres"})
    assert url.drivername == "postgresql+psycopg"
    assert url.port == 5432


@pytest.mark.parametrize("raw", ["", None])
def test_postgres_blank_port_falls_back_to_5432(raw):
    env = {**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres"}
    if raw is not None:
        env["PASSWORDEXCHANGE_DBPORT"] = raw
    assert oauth_db.build_url(env).port == 5432


def test_url_is_a_sqlalchemy_url_object_not_a_string():
    assert isinstance(oauth_db.build_url(dict(BASE)), URL)


@pytest.mark.parametrize("fn", ["build_url", "make_engine"])
def test_unknown_driver_fails_naming_the_variable(fn):
    with pytest.raises(Exception, match="PASSWORDEXCHANGE_DBDRIVER"):
        getattr(oauth_db, fn)({**BASE, "PASSWORDEXCHANGE_DBDRIVER": "bogus"})


def test_non_numeric_port_fails_naming_the_variable():
    with pytest.raises(ValueError, match="PASSWORDEXCHANGE_DBPORT"):
        oauth_db.build_url(
            {**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres", "PASSWORDEXCHANGE_DBPORT": "not-a-port"}
        )


def test_make_engine_defaults_to_one_connection_and_pings():
    # Shared sre-bible budget (#568): 1 connection per pod unless overridden.
    engine = oauth_db.make_engine({**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres"})
    try:
        assert engine.pool.size() == 1
        assert engine.pool._max_overflow == 0
        assert engine.pool._recycle == 1800
        assert engine.pool._pre_ping is True
    finally:
        engine.dispose()


@settings(max_examples=25)
@given(size=st.integers(min_value=1, max_value=20), overflow=st.integers(min_value=0, max_value=20))
def test_make_engine_honours_pool_env(size, overflow):
    env = {
        **BASE,
        "PASSWORDEXCHANGE_DBDRIVER": "postgres",
        "OAUTHDB_POOL_SIZE": str(size),
        "OAUTHDB_MAX_OVERFLOW": str(overflow),
    }
    engine = oauth_db.make_engine(env)
    try:
        assert engine.pool.size() == size
        assert engine.pool._max_overflow == overflow
    finally:
        engine.dispose()


@pytest.mark.parametrize(
    "variable, raw",
    [
        ("OAUTHDB_POOL_SIZE", "lots"),
        ("OAUTHDB_POOL_SIZE", "0"),
        ("OAUTHDB_MAX_OVERFLOW", "-1"),
        ("OAUTHDB_MAX_OVERFLOW", "1.5"),
    ],
)
def test_invalid_pool_env_fails_naming_the_variable(variable, raw):
    with pytest.raises(ValueError, match=variable):
        oauth_db.make_engine({**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres", variable: raw})


def test_make_engine_uses_the_url_from_build_url():
    env = {**BASE, "PASSWORDEXCHANGE_DBDRIVER": "postgres", "PASSWORDEXCHANGE_DBPORT": "6543"}
    engine = oauth_db.make_engine(env)
    try:
        assert engine.url == oauth_db.build_url(env)
        assert engine.dialect.name == "postgresql"
    finally:
        engine.dispose()


@settings(max_examples=200)
@given(user=text, password=text, db=text, host=hostname, p=port)
def test_url_object_carries_arbitrary_values_verbatim(user, password, db, host, p):
    env = {
        "PASSWORDEXCHANGE_DBDRIVER": "postgres",
        "OAUTHDB_USER": user,
        "OAUTHDB_PASSWORD": password,
        "OAUTHDB_NAME": db,
        "PASSWORDEXCHANGE_DBHOST": host,
        "PASSWORDEXCHANGE_DBPORT": str(p),
    }
    url = oauth_db.build_url(env)
    assert (url.username, url.password, url.host, url.port, url.database) == (
        user, password, host, p, db,
    )


SSL_MODES = ["disable", "require", "verify-ca", "verify-full"]


@pytest.mark.parametrize("extra", [{}, {"OAUTHDB_SSLMODE": ""}])
def test_unset_sslmode_leaves_the_url_without_one(extra):
    # libpq then applies its own default, which is today's behaviour.
    assert dict(oauth_db.build_url({**BASE, **extra}).query) == {}


@pytest.mark.parametrize("mode", SSL_MODES)
def test_sslmode_reaches_the_driver_connect_arguments(mode):
    engine = oauth_db.make_engine({**BASE, "OAUTHDB_SSLMODE": mode})
    try:
        assert roundtrip(engine.url).query["sslmode"] == mode
        _, kwargs = engine.dialect.create_connect_args(engine.url)
        assert kwargs["sslmode"] == mode
    finally:
        engine.dispose()


@settings(max_examples=200)
@given(mode=st.text(min_size=1, max_size=20).filter(lambda m: m not in SSL_MODES))
def test_any_other_sslmode_is_rejected_naming_the_variable(mode):
    with pytest.raises(ValueError, match="OAUTHDB_SSLMODE"):
        oauth_db.build_url({**BASE, "OAUTHDB_SSLMODE": mode})


@pytest.mark.parametrize("mode", ["allow", "prefer", "Require", " require"])
def test_near_miss_sslmodes_are_rejected(mode):
    with pytest.raises(ValueError, match="verify-full"):
        oauth_db.make_engine({**BASE, "OAUTHDB_SSLMODE": mode})
