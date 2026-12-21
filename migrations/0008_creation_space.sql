ALTER TABLE studio.projects ADD COLUMN creation_space boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX projects_one_creation_space
    ON studio.projects (organization_id, owner_id) WHERE creation_space;

-- Protect the invariant even during a mixed-version rollout. Project ownership
-- and the system flag are never editable metadata on this class of project.
CREATE FUNCTION studio.guard_creation_space() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'projects' THEN
        IF TG_OP = 'DELETE' THEN
            IF OLD.creation_space THEN
                RAISE EXCEPTION 'immutable creation space';
            END IF;
            RETURN OLD;
        END IF;
        IF OLD.creation_space IS DISTINCT FROM NEW.creation_space OR
           (OLD.creation_space AND (OLD.project_id <> NEW.project_id OR OLD.owner_id <> NEW.owner_id OR
            OLD.organization_id <> NEW.organization_id OR NEW.deleted)) THEN
            RAISE EXCEPTION 'immutable creation space';
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        IF EXISTS (SELECT 1 FROM studio.projects p WHERE p.project_id=OLD.project_id AND p.creation_space) THEN
            RAISE EXCEPTION 'immutable creation space membership';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
    END IF;
    IF EXISTS (
        SELECT 1 FROM studio.projects p WHERE p.organization_id=NEW.organization_id
          AND p.project_id=NEW.project_id AND p.creation_space
          AND (p.owner_id<>NEW.subject_id OR NEW.role<>'owner')
    ) THEN
        RAISE EXCEPTION 'private creation space';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER project_creation_guard BEFORE UPDATE OR DELETE ON studio.projects
    FOR EACH ROW EXECUTE FUNCTION studio.guard_creation_space();
CREATE TRIGGER project_creation_guard BEFORE INSERT OR UPDATE OR DELETE ON studio.project_members
    FOR EACH ROW EXECUTE FUNCTION studio.guard_creation_space();
ALTER TABLE studio.projects ENABLE ALWAYS TRIGGER project_creation_guard;
ALTER TABLE studio.project_members ENABLE ALWAYS TRIGGER project_creation_guard;
