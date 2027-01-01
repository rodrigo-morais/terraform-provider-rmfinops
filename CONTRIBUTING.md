# Contributing

Work on a branch in the main checkout. Create separate Git worktrees only when multiple agents are coding different features at the same time.

Use a Conventional Commit pull request title. Run the Docker checks with synthetic information. Do not include Terraform state, plan files, real accounts, tokens or passwords.

The generated client under `client/generated.go` is a snapshot from the controller's OpenAPI generator. Compare it byte for byte with that repository after each contract change. Provider-specific transport code adds the Terraform owner header. Keep the token outside the schema. Update documentation and test the ownership transfer, import and empty second plan before release.

Use independent semantic version tags with a changelog covering supported controller APIs, state schema changes and required migrations. Only a deliberately pushed version tag with an offline-signed manifest can publish a GitHub prerelease after verification. Installation, cloud changes and Terraform Registry publication remain separate. Protect main after initial publication, require passing checks and resolved conversations, then use squash merges.
