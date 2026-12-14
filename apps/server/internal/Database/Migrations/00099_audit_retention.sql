-- dhow:phase expand
-- +goose Up
CREATE TABLE "AuditAnchors" (
    "Id"            uuid        PRIMARY KEY DEFAULT uuidv7(),
    "CreatedAt"     timestamptz NOT NULL DEFAULT now(),
    "UpdatedAt"     timestamptz NOT NULL DEFAULT now(),
    "IsDeleted"     boolean     NOT NULL DEFAULT false,
    "ChainKey"      TEXT        NOT NULL CHECK (char_length("ChainKey") BETWEEN 1 AND 100),
    "OrganizationId" uuid        REFERENCES "Organizations" ("Id"),
    "LastSeq"       bigint      NOT NULL CHECK ("LastSeq" > 0),
    "LastHash"      bytea       NOT NULL CHECK (octet_length("LastHash") = 32),
    "PrunedCount"   bigint      NOT NULL CHECK ("PrunedCount" > 0),
    "PrunedThrough" timestamptz NOT NULL
);

CREATE UNIQUE INDEX "UX_AuditAnchors_ChainKey" ON "AuditAnchors" ("ChainKey");

-- +goose StatementBegin
CREATE FUNCTION "AuditAnchors_Guard"() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR TG_OP = 'TRUNCATE' THEN
        RAISE EXCEPTION 'AuditAnchors is append-only: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
    END IF;
    IF current_setting('dhow.audit_purge', true) IS DISTINCT FROM 'on' THEN
        RAISE EXCEPTION 'AuditAnchors is written only by the audit purge: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND (NEW."ChainKey" <> OLD."ChainKey" OR NEW."LastSeq" <= OLD."LastSeq") THEN
        RAISE EXCEPTION 'AuditAnchors only moves forward' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER "TR_AuditAnchors_Guard"
    BEFORE INSERT OR UPDATE OR DELETE ON "AuditAnchors"
    FOR EACH ROW EXECUTE FUNCTION "AuditAnchors_Guard"();

CREATE TRIGGER "TR_AuditAnchors_NoTruncate"
    BEFORE TRUNCATE ON "AuditAnchors"
    FOR EACH STATEMENT EXECUTE FUNCTION "AuditAnchors_Guard"();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION "AuditEvents_RejectChange"() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE'
        AND current_setting('dhow.audit_purge', true) = 'on'
        AND OLD."CreatedAt" < now() - interval '90 days'
        AND EXISTS (
            SELECT 1 FROM "AuditAnchors" a
            WHERE a."ChainKey" = CASE WHEN OLD."OrganizationId" IS NULL THEN 'instance' ELSE 'org:' || OLD."OrganizationId"::text END
              AND a."LastSeq" >= OLD."Seq"
        ) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'AuditEvents is append-only: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE "AuditAnchors";
DROP FUNCTION "AuditAnchors_Guard"();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION "AuditEvents_RejectChange"() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'AuditEvents is append-only: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd
