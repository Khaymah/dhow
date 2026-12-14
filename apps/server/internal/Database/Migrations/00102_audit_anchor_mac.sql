-- dhow:phase expand
-- +goose Up
ALTER TABLE "AuditAnchors" ADD COLUMN "MacKeyVersion" integer;
ALTER TABLE "AuditAnchors" ADD COLUMN "Mac" bytea;
ALTER TABLE "AuditAnchors" ADD CONSTRAINT "CK_AuditAnchors_Mac" CHECK (
    ("Mac" IS NULL) = ("MacKeyVersion" IS NULL) AND ("Mac" IS NULL OR octet_length("Mac") = 32)
) NOT VALID;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION "AuditAnchors_Guard"() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR TG_OP = 'TRUNCATE' THEN
        RAISE EXCEPTION 'AuditAnchors is append-only: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
    END IF;
    IF current_setting('dhow.audit_purge', true) IS DISTINCT FROM 'on' THEN
        RAISE EXCEPTION 'AuditAnchors is written only by the audit purge: % is not allowed', TG_OP USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND NEW."ChainKey" <> OLD."ChainKey" THEN
        RAISE EXCEPTION 'AuditAnchors only moves forward' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND NEW."LastSeq" < OLD."LastSeq" THEN
        RAISE EXCEPTION 'AuditAnchors only moves forward' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND NEW."LastSeq" = OLD."LastSeq" AND (
        NEW."LastHash" <> OLD."LastHash" OR NEW."PrunedCount" <> OLD."PrunedCount"
        OR NEW."PrunedThrough" <> OLD."PrunedThrough" OR NEW."OrganizationId" IS DISTINCT FROM OLD."OrganizationId"
    ) THEN
        RAISE EXCEPTION 'AuditAnchors only moves forward' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION "AuditAnchors_Guard"() RETURNS trigger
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
ALTER TABLE "AuditAnchors" DROP CONSTRAINT "CK_AuditAnchors_Mac";
ALTER TABLE "AuditAnchors" DROP COLUMN "Mac";
ALTER TABLE "AuditAnchors" DROP COLUMN "MacKeyVersion";
