#!/bin/sh
set -eu
psql --set ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
    --set "cross_pass=$CROSSBORDER_PASSWORD" --set "ins_pass=$INSURANCE_PASSWORD" <<'SQL'
CREATE ROLE crossborder LOGIN PASSWORD :'cross_pass';
CREATE ROLE insurance LOGIN PASSWORD :'ins_pass';
CREATE DATABASE crossborder OWNER crossborder;
CREATE DATABASE insurance OWNER insurance;
REVOKE CONNECT ON DATABASE crossborder FROM PUBLIC;
REVOKE CONNECT ON DATABASE insurance FROM PUBLIC;
REVOKE CONNECT ON DATABASE asterflow FROM PUBLIC;
GRANT CONNECT ON DATABASE crossborder TO crossborder;
GRANT CONNECT ON DATABASE insurance TO insurance;
SQL
