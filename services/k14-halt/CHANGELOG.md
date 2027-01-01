# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Rules of the kill switch: halts of all scopes, the second person for the installation, release with observation and the return from it, entries for the evidence chain and events.
- Several nodes with the same halts: Raft over mTLS, one port for the nodes only, forming of a cluster by permission, no vote without data, and no answer without a majority.
- The unit runs: settings, health, and the state of the halts, once and as a stream (`getState`, `streamState`).
- An instance that cannot vouch for the halts ends the connections of its callers, so that they get to another one.
- K14 stops everything when K13 gives no sign of life for 30 seconds or says that it is halted, and takes writing from the installation when K18 is missing for 60 seconds. Both halts end by themselves after an observation. A finding of K15 brings a halt back from its observation.
- Every change of a halt gets into the evidence chain and on the event transport, in the order of the changes. What waits for one of them stays in the replicated state and is shown in the health report; a mark stands before entries that K13 got late.
- K14 has K19 revoke the open action tokens of what is halted, and tries until that is done or the halt is over. The halt and the health report show what is open.
- K15 gets the number and the age of the halts in force by scope, how many halts and releases of the installation wait for a second person, and for how long something waits for K13, the transport or K19.
- People and K21 order halts; the second person confirms one of the installation; people release halts, signed by K18, and see those that they may order or release, page by page. They also learn which scopes they may halt and release. A target whose form cannot be one of its scope is refused, such as the ID of a registry entry for a tool, because its halt would stop nothing. While K03 is away, a remembered role is enough to halt.
- Every halt says since when it is in force, why it came back from its observation, and has a revision that grows with each of its changes. Whoever confirms or releases a halt gives back the revision they have seen; with another one nothing changes (`k14.halt.v1` 0.9, `k14.errors.v1` 0.4). Before that, somebody with an old page could release a halt that had come back for another reason, or end one of the installation without knowing that a first person had already agreed and why.
- The update to the halts with revisions goes one way: update all nodes of K14 together, and K01 and K21 directly after them, while nothing is halted. Going back halts everything, because the version before cannot read the new log. Until K01 and K21 are updated, people see no halts and cannot confirm or release any, and an order that ends in an error is in force all the same (K14 LLD 3.8).
- Before the update to this version, look once in K04 for tools (entries of the kind `tool`) whose `subject` has the form of a UUID. No halt can name such a tool any more, so it needs another ID first.
- An instance whose volume hangs or is full counts as lost: the others elect another leader, and the instance says why it does not vouch. It no longer ends its process then, and comes back when the volume does.
