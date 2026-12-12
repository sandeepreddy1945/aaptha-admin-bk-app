-- Runs during first PostgreSQL initialization; Casdoor gets its own database.
SELECT format('CREATE DATABASE casdoor OWNER %I', current_user)
WHERE NOT EXISTS (
    SELECT 1 FROM pg_database WHERE datname = 'casdoor'
)
\gexec

\connect casdoor

GRANT CONNECT ON DATABASE casdoor TO CURRENT_USER;
GRANT USAGE, CREATE ON SCHEMA public TO CURRENT_USER;

DO $$
BEGIN
    IF NOT has_database_privilege(current_user, current_database(), 'CONNECT')
       OR NOT has_schema_privilege(current_user, 'public', 'USAGE')
       OR NOT has_schema_privilege(current_user, 'public', 'CREATE') THEN
        RAISE EXCEPTION 'PostgreSQL user % cannot access the Casdoor database and public schema', current_user;
    END IF;
END
$$;

-- Helpdesk gets its own database with the same privileges as Casdoor.
SELECT format('CREATE DATABASE helpdesk OWNER %I', current_user)
WHERE NOT EXISTS (
    SELECT 1 FROM pg_database WHERE datname = 'helpdesk'
)
\gexec

\connect helpdesk

GRANT CONNECT ON DATABASE helpdesk TO CURRENT_USER;
GRANT USAGE, CREATE ON SCHEMA public TO CURRENT_USER;

DO $$
BEGIN
    IF NOT has_database_privilege(current_user, current_database(), 'CONNECT')
       OR NOT has_schema_privilege(current_user, 'public', 'USAGE')
       OR NOT has_schema_privilege(current_user, 'public', 'CREATE') THEN
        RAISE EXCEPTION 'PostgreSQL user % cannot access the helpdesk database and public schema', current_user;
    END IF;
END
$$;
