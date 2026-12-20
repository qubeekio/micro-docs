# Reporting a vulnerability

Report suspected vulnerabilities privately to the repository owner through your established confidential channel. Do not open an issue or pull request. This includes draft exposure, access to module collections through generic CMS tools, unexpected publishing rights or a preview that shows the wrong revision.

Include the Micro and Micro Docs versions or commits, the affected listener and route, the expected permissions, what happened and the impact. Give the shortest reproduction you can using synthetic pages and placeholder product names. Identify the host role without sending the token itself.

Test only in an isolated environment you control. Omit database connection strings, credentials, preview links, private content and raw request logs. If a credential or preview link has already leaked, alert the operator immediately through the same private channel. Coordinate disclosure with the owner before sharing any details.

## Deployment boundaries

Only expose the public routes you intend readers to use. The public documentation lists, catalog and public `POST /mcp` require no credentials. Keep Micro's management and MCP listeners private, including `/editor/mcp`. A host token also grants access to other enabled Micro interfaces for that role. `ExtensionForProducts` limits product access on `/editor/mcp` only. It does not restrict generic CMS tools or direct Go calls.

Anyone with a valid preview link can read the specified revision. Keep the host signing key on the server, exclude authorization headers and URL fragments from telemetry and never cache preview responses.

The embedded Go store trusts its caller. Applications that use it directly must enforce their own product, draft and publication permissions. See [Access](README.md#access) and [Preview links](README.md#preview-links).
