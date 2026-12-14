CREATE TABLE studio.project_groups (
 organization_id uuid NOT NULL,
 group_id uuid NOT NULL,
 name text NOT NULL CHECK(char_length(name) BETWEEN 1 AND 80),
 revision bigint NOT NULL DEFAULT 1,
 members jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(members)='object'),
 grants jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(grants)='object'),
 PRIMARY KEY(organization_id,group_id),
 UNIQUE(organization_id,name)
);
CREATE TABLE studio.project_direct_roles (
 organization_id uuid NOT NULL, project_id uuid NOT NULL, subject_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('editor','reader')),
 PRIMARY KEY(organization_id,project_id,subject_id),
 FOREIGN KEY(organization_id,project_id) REFERENCES studio.projects(organization_id,project_id)
);
INSERT INTO studio.project_direct_roles SELECT organization_id,project_id,subject_id,role FROM studio.project_members WHERE role <> 'owner';
CREATE TRIGGER project_handoff_gate BEFORE INSERT OR UPDATE OR DELETE OR TRUNCATE ON studio.project_groups FOR EACH STATEMENT EXECUTE FUNCTION studio.project_check_writer();
ALTER TABLE studio.project_groups ENABLE ALWAYS TRIGGER project_handoff_gate;
CREATE TRIGGER project_handoff_gate BEFORE INSERT OR UPDATE OR DELETE OR TRUNCATE ON studio.project_direct_roles FOR EACH STATEMENT EXECUTE FUNCTION studio.project_check_writer();
ALTER TABLE studio.project_direct_roles ENABLE ALWAYS TRIGGER project_handoff_gate;
