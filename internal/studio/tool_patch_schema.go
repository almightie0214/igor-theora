package studio

const patchToolSchema = `{"type":"object","properties":{"files":{"type":"array","minItems":1,"items":{"type":"object","properties":{"path":{"type":"string"},"operation":{"type":"string","enum":["create","update","delete"]},"content":{"type":"string"},"hunks":{"type":"array","items":{"type":"object","properties":{"old":{"type":"string","minLength":1},"new":{"type":"string"}},"required":["old","new"],"additionalProperties":false}}},"required":["path","operation"],"additionalProperties":false}}},"required":["files"],"additionalProperties":false}`
