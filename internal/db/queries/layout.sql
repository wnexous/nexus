-- name: RenameCardFolder :exec
-- A memory that went to another folder stays plugged where it was.
UPDATE agent_cards a SET folder = @to_folder
WHERE a.folder = @from_folder
  AND NOT EXISTS (SELECT 1 FROM agent_cards c WHERE c.agent_slug = a.agent_slug AND c.folder = @to_folder);

-- name: UnplugFolder :exec
-- A memory that is no more, unplugged from every agent.
DELETE FROM agent_cards WHERE folder = @folder;

-- name: MovePublic :exec
-- A public file that went to another path keeps its link.
UPDATE public_files SET path = @to_path WHERE path = @from_path;

-- name: ProfilePhotos :many
SELECT handle, photo FROM profile_looks WHERE photo <> '';

-- name: SetProfilePhoto :exec
UPDATE profile_looks SET photo = @photo WHERE handle = @handle;

-- name: OpenSessions :many
SELECT id, system, files FROM agent_sessions WHERE closed_at IS NULL;

-- name: SetSessionSystemFiles :exec
UPDATE agent_sessions SET system = @system, files = @files WHERE id = @id;
