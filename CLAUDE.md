# bq268-edl — coding conventions

## Direct over abstract

This is a dedicated tool, not a library. Always prefer the most direct and
obviously correct approach over reusable abstractions:

- Handle behaviour in the function that already owns the relevant state, not
  via wrapper types or middleware inserted by the caller.
  Example: zero-padding during writes belongs in `sendData` (which owns the
  send loop and knows `totalBytes`), not in a `zeroPadReader` wrapper created
  by the caller.
- Don't create helpers, types, or indirection for a single call site.
- Don't design for hypothetical reuse.
