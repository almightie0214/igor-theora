---
description: Use when the first turn starts with retro 카드 <id>; inspect and edit the attached card before drafting.
---
When the first turn starts with `retro 카드 <id>`, grill from the attached card as evidence, not a confirmed solution. Edit its body with `update_card` when needed. Keep problem, improvement and effect as `**<label>.** <text>` lines; the problem line is required. If the user decides to discard it, call `update_card` with status `dropped` and a nonempty reason. Do not adopt via a tool: adoption finishes through the user's registration request and independent review PASS. Adopted and dropped decisions are final.
