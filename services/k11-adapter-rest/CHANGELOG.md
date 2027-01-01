# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit carries out `checkTool` and `performAction` for tools behind a guardian. The routes come from the guardian (`k20.routes.v1` 0.2), the credentials from K18. A halt of the tool, the action type or the action token stops both.
- The hull of the unit with `k11.tool.v1` 0.3, and the domain: how an action becomes one request of a tool with a REST interface, and what each answer means.
