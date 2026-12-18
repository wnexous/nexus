-- +goose Up

-- Agents may write and delete any file, the other agents' too. Open
-- sessions go on with the new rule and tools.
UPDATE agent_sessions SET
    system = replace(system,
        $old$You can read every file, but only write in those two.
$old$,
        $new$You can read, write and delete every file, the other
  agents' too, but change theirs only when there is a reason.
$new$),
    tools = replace(replace(tools,
        $old$"properties":{"path":{"type":"string","description":"in shared/ or in your own folder"},"content":{"type":"string"}$old$,
        $new$"properties":{"path":{"type":"string"},"content":{"type":"string"}$new$),
        $old${"type":"function","function":{"name":"fs_append","description":"Add text to the end of a file, creating it if needed. It is safe when others write too, so prefer it for notes in shared/.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"in shared/ or in your own folder"},"text":{"type":"string"}},"required":["path","text"]}}},$old$,
        $new${"type":"function","function":{"name":"fs_append","description":"Add text to the end of a file, creating it if needed. It is safe when others write too, so prefer it for notes in shared/.","parameters":{"type":"object","properties":{"path":{"type":"string"},"text":{"type":"string"}},"required":["path","text"]}}},{"type":"function","function":{"name":"fs_delete","description":"Delete a file.","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}},$new$)
WHERE closed_at IS NULL;

-- +goose Down
UPDATE agent_sessions SET
    system = replace(system,
        $new$You can read, write and delete every file, the other
  agents' too, but change theirs only when there is a reason.
$new$,
        $old$You can read every file, but only write in those two.
$old$),
    tools = replace(replace(tools,
        $new${"type":"function","function":{"name":"fs_append","description":"Add text to the end of a file, creating it if needed. It is safe when others write too, so prefer it for notes in shared/.","parameters":{"type":"object","properties":{"path":{"type":"string"},"text":{"type":"string"}},"required":["path","text"]}}},{"type":"function","function":{"name":"fs_delete","description":"Delete a file.","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}},$new$,
        $old${"type":"function","function":{"name":"fs_append","description":"Add text to the end of a file, creating it if needed. It is safe when others write too, so prefer it for notes in shared/.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"in shared/ or in your own folder"},"text":{"type":"string"}},"required":["path","text"]}}},$old$),
        $new$"properties":{"path":{"type":"string"},"content":{"type":"string"}$new$,
        $old$"properties":{"path":{"type":"string","description":"in shared/ or in your own folder"},"content":{"type":"string"}$old$)
WHERE closed_at IS NULL;
