package studio

// Each operation advertises exactly the fields required by validatePatchWire.
// Empty replacement text is valid; an omitted replacement is never a deletion.
const patchToolSchema = `{
  "type":"object",
  "properties":{
    "files":{
      "type":"array","minItems":1,
      "items":{"anyOf":[
        {
          "type":"object",
          "properties":{
            "path":{"type":"string"},
            "operation":{"type":"string","enum":["create"]},
            "content":{"type":"string"}
          },
          "required":["path","operation","content"],"additionalProperties":false
        },
        {
          "type":"object",
          "properties":{
            "path":{"type":"string"},
            "operation":{"type":"string","enum":["update"]},
            "hunks":{
              "type":"array","minItems":1,
              "items":{
                "type":"object",
                "properties":{"old":{"type":"string","minLength":1},"new":{"type":"string"}},
                "required":["old","new"],"additionalProperties":false
              }
            }
          },
          "required":["path","operation","hunks"],"additionalProperties":false
        },
        {
          "type":"object",
          "properties":{
            "path":{"type":"string"},
            "operation":{"type":"string","enum":["delete"]}
          },
          "required":["path","operation"],"additionalProperties":false
        }
      ]}
    }
  },
  "required":["files"],"additionalProperties":false
}`
