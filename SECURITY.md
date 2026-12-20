# Reporting a vulnerability

Report suspected vulnerabilities privately to the repository owner through your established confidential channel. Do not open an issue or pull request. This includes draft exposure, access across products, unexpected publishing rights or a preview that shows the wrong revision.

Include the Micro Docs version or commit, the affected interface, the expected permissions, what happened and the impact. Give the shortest reproduction you can using synthetic pages and placeholder product names. Describe token scopes without sending the token itself.

Test only in an isolated environment you control. Omit database connection strings, credentials, preview links, private content and raw request logs. If a credential or preview link has already leaked, alert the operator immediately through the same private channel. Coordinate disclosure with the owner before sharing any details.

## Deployment boundaries

Publish only the routes you intend readers to use. The public documentation API and `/mcp` do not authenticate readers. Restrict `/editor/mcp` at the network boundary as well as with bearer tokens. Never proxy the internal Micro listeners to the internet. Keep preview signing keys on the server and exclude authorization headers and URL fragments from telemetry.

The embedded Go store trusts its caller. Applications that use it directly must enforce their own product, draft and publication permissions. See [Access](README.md#access) and [Preview links](README.md#preview-links).
