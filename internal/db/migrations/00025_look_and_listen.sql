-- +goose Up

-- Agents look at images and PDFs, like those that arrive on WhatsApp, with
-- fs_look: open sessions get it too. Audio is transcribed by the provider of
-- this setting, "<provider>/<model>", or by the first of the kind Groq.
UPDATE agent_sessions SET tools = replace(tools, $old${"type":"function","function":{"name":"fs_delete","description":"Delete a file.","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}},$old$, $new${"type":"function","function":{"name":"fs_delete","description":"Delete a file.","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}},{"type":"function","function":{"name":"fs_look","description":"Look at an image (JPEG, PNG, GIF or WebP) or a PDF in the files, like the media that arrives on WhatsApp: your model answers the question about it in a call apart, and only the answer stays in your session. Your model must take images or PDFs.","parameters":{"type":"object","properties":{"path":{"type":"string"},"question":{"type":"string","description":"what you want to know, like: describe it, or: what is the total of this receipt?"}},"required":["path","question"]}}},$new$)
WHERE closed_at IS NULL AND tools NOT LIKE '%"fs_look"%';

INSERT INTO settings (key, value) VALUES ('audio_transcription', '');

-- +goose Down
DELETE FROM settings WHERE key = 'audio_transcription';
UPDATE agent_sessions SET tools = replace(tools, $new${"type":"function","function":{"name":"fs_look","description":"Look at an image (JPEG, PNG, GIF or WebP) or a PDF in the files, like the media that arrives on WhatsApp: your model answers the question about it in a call apart, and only the answer stays in your session. Your model must take images or PDFs.","parameters":{"type":"object","properties":{"path":{"type":"string"},"question":{"type":"string","description":"what you want to know, like: describe it, or: what is the total of this receipt?"}},"required":["path","question"]}}},$new$, '')
WHERE closed_at IS NULL;
