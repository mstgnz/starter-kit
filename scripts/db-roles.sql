-- db-roles.sql: the three login roles of the starter database (database.md §12).
--
--   starter_writer  owns the schema; runs migrations. Credentials stay with the owner.
--   starter_app     the API: DML on tables, USAGE and SELECT on sequences, no DDL.
--   starter_reader  local tooling: read-only.
--
-- Target: the project's database, connected as a superuser or the cloud admin role,
-- after the database itself exists. CREATE DATABASE cannot run inside a transaction, so
-- run it alone first:  CREATE DATABASE starter;
-- Rename "starter" in the role names when the kit becomes a project.
--
-- Expected: three roles created; no table rows change. The file ends in ROLLBACK: read
-- the verification output, change the last line to COMMIT, run it again. Passwords are
-- set afterwards, one role at a time, from a password manager; never in this file and
-- never in a query a client keeps in its history.
--
-- Undo (commented, run as the same admin role):
--   DROP OWNED BY starter_app;    DROP ROLE starter_app;
--   DROP OWNED BY starter_reader; DROP ROLE starter_reader;
--   ALTER DATABASE <db> OWNER TO <previous owner>; DROP OWNED BY starter_writer; DROP ROLE starter_writer;

BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';

CREATE ROLE starter_writer LOGIN;
CREATE ROLE starter_app LOGIN;
CREATE ROLE starter_reader LOGIN;

-- The database and its public schema belong to the writer; nobody else creates objects.
DO $$
BEGIN
    EXECUTE format('ALTER DATABASE %I OWNER TO starter_writer', current_database());
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO starter_app, starter_reader', current_database());
END $$;
ALTER SCHEMA public OWNER TO starter_writer;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO starter_app, starter_reader;

-- Every table and sequence the writer creates from now on.
ALTER DEFAULT PRIVILEGES FOR ROLE starter_writer IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO starter_app;
ALTER DEFAULT PRIVILEGES FOR ROLE starter_writer IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO starter_app;

GRANT pg_read_all_data TO starter_reader;
ALTER ROLE starter_reader SET default_transaction_read_only = on;

-- Verification: three login roles, and the default privileges the app role receives.
SELECT rolname, rolcanlogin, rolsuper, rolcreatedb, rolcreaterole
FROM pg_roles WHERE rolname IN ('starter_writer', 'starter_app', 'starter_reader') ORDER BY rolname;
SELECT pg_get_userbyid(defaclrole) AS creator, defaclobjtype AS object_type, defaclacl AS grants
FROM pg_default_acl ORDER BY defaclobjtype;

ROLLBACK;
