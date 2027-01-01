# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- A destruction certificate of K18 names the versions of the key that it is about (`keys.Certificate.Versions`), and `Names` says whether the one of a sealed thing is among them.
- A destruction certificate of K18 says where the evidence chain has it (`keys.Certificate.Evidence`), and `Vault.Unrecord` keeps it away in the stand-in. `Vault.Clock` gives the certificates the clock of a test, and `Vault.Forget` lets the stand-in lose a ring as a restore does.
- Package `lost`: ends what the chain has a beginning of but no end, for all components that announce what they do.
- Writer for the evidence chain that checks every entry against the catalogue first.
- Follower of the halt state with stream, polling and a limit of 30 seconds.
- Stand-ins for K13 and K14 in tests.
- The stand-in for K13 can stop after a number of entries: `Chain.FailAfter`.
- The stand-in for K02 has groups: `Issuer.Group`, for units that call `listGroupMembers`.
- Signatures, verification keys and data keys of K18.
- `keys.Service.Past`: which keys of a purpose K18 has locked, and whether it has made a signature with one of them. The stand-in for K18 answers this as well, and `Vault.ForgetSignatures` lets its journal lose what it has signed.
- Signatures with ES256 for systems outside the platform, for purposes that are registered exceptions.
- An index for texts that are stored only in sealed form.
- Tokens for calls to the next component, and the cut-off list for tokens of callers.
- Access decisions of K03.
- `trust.Connect`, which makes these connections from the settings of a unit.
- Stand-ins for K02, K03 and K18, and a way to run a unit against all of them.
- `Kernel.Guarded`: the settings of a server whose callers, halts and refusals the trust kernel decides.
- Package `contracttest`: a check of every contract a unit provides, for the tests of each component.
- Stand-in for the collector of K15; `contracttest` checks that a unit reports to it and names nobody.
- Decisions about many resources with a data class and the marks of an agent session, which only the session proxy of K06 may send.
- Package `catalogue`: the data classes and sensitivity labels of K03, followed as long as the unit runs; all classes by rank with their descriptions.
- Package `catalogue`: the purposes, data classes and sensitivity labels of K03, followed as long as the unit runs. A purpose names its paths.
- `evidence.Reader.Epoch`: the epoch in which the chain takes entries, for a component that keeps it in its database and so finds a loss of both.
- `evidence.Reader`: the entries a component has written itself, by type and time, for repeating its deletions after a restore.
- `evidence.Reader`: the entries a component has written itself, by type and time, for repeating its deletions after a restore, each with its run.
- `evidence.Reader`: the entries a component has written itself, by type and time, for repeating its deletions after a restore. `After` gives those that follow an entry, so a component that compares its own records with the chain reads each one once; an entry names its run and its epoch.
- The stand-in for K18 refuses a destroyed key with `forbidden.destroyed`, and a ring that is created again has the next version of its key.
- The stand-in for K18 answers like K18 when nothing of a ring is left: with the certificate that says so, or with a new one for a ring whose keys went one by one. `Vault.Compromise` destroys the key of a ring alone. Before, a second process learned that there never was such a ring.
- `keys.DestroyRing`; the stand-in for K18 destroys rings, and opens and creates the ring of a person only with the token of that person.
- `evidence.Reader.Since`: the entries of a type since a time, over all epochs of the evidence chain, for a component that repeats what its database has lost.
- `evidence.Reader.OfRun`: the entries a component has written in a run, with the area and the people of each.
- `keys.Certificate` says when a ring is destroyed and when no backup has it any more, and has the certificate as K18 has sent it. In tests a legal hold can keep a ring, and the key store can be slow.
- The stand-in for K13 gives entries back with the leaf that their content has, and passes on the proofs that a test makes.
- The stand-ins answer the catalogues of K03, the people and user assertions of K02 and the search of K13.
- `keys.Service.CreateKey` for the purposes of K18 whose key exists only on request of the component.
- A component's own token for the area that a call names; before, it was always for the first one that K02 lists.
- The stand-in for K02 signs people in and keeps their sessions, for the tests of K01.
- The stand-in for K02 says in `session_idle` how long a session goes on without another token; `Issuer.Idle` changes it.
- `tokens.Endpoint` and `tokens.Refusal`: requests to K02's token endpoint of every kind, for K01.
- `contracttest.Unit.Neighbours`: stand-ins for components without which a unit can answer nothing.
- `catalogue.Catalogue.Covered`: whether a scope follows a pattern of K03, and the types of the resources it is about.
- The stand-ins also take the tokens of the real K02 when that is the unit under test.
- `keys.Service.KeySetSince`: a key set that is new enough to tell whether a signature by an unknown key counts.
- `keys.Service.Published`: the one way to check the signature of another component. `Vault.Lock` and `Vault.Renew` make an emergency rotation in tests.
- A refusal of the token endpoint names the evidence entry of K02, and a halt its origin. The stand-in for K02 answers in the same way.
- `trusttest.OAuth`: the form of K02's errors, for tests that play K02 themselves. The stand-in has the connections `staff` and `partners`, and refuses a sign-in over any other one.
- `evidence.Reader` gives the source of an entry and stops with `ErrWriter` at one of an exact type that somebody else has written; `Chain.Forge` for tests of it.
- An entry that waits in a component can keep the version of its type (`evidence.Entry.Version`) and is sent with it after an update. `evidence.Stored` has the version, and a version that this release does not know ends the reading with `evidence.ErrVersion`. For tests: `trusttest.Chain.Accept` and `trusttest.Aged`.
- `evidence.Reader` reads the next version of a type, which the catalogue names one release before anybody writes it. The stand-in for K13 takes it too.
- `trusttest.Visitor.Halted`: a halt stops the sign-in at the stand-in for K02, and the browser comes back with `error_class=halted`.
- `getBeginning` of the stand-in for K13, and `Chain.Begin`, which sets that time for a component under test with a clock of its own.
- `keys.Certificate.Until`: the last version of a ring for which the end of its data holds, also when K18 does not know it. `Names` counts all up to it.
- `Vault.HaltWrapping` and `Vault.Release` halt one wrapping key in tests; `Vault.RenewWrapping` gives it a new version during the halt.

### Changed

- The stand-in for K03 denies what a purpose rules out in every installation, whatever the test allows: a purpose that the shipped catalogue does not have, such as `system.*`, and one that is not for agents, for actions or for the data class of the resource. `Asked` has the purpose, and why it was denied.
- `evidence.Reader.After` reads all epochs of the evidence chain (K13 LLD 6.1), so a component also finds what it has written before a loss. `Each` and `OfRun` stay in the current one, also when a loss comes between two pages. `After` takes and returns an `evidence.Mark` instead of the last entry, and `evidence.ErrEpoch` says that entries were lost since and the component has to begin again. `Mark.Epoch` is the epoch that takes entries, so a component can tell what is from before a loss. `trusttest.Chain.Lose` begins a new epoch in tests.
- The conditions of readiness name the component that is missing (K02, K03, K14).
- The stand-in for K13 names the epoch in the answer to a search, as the contract demands.
- `keys.Service.CreateRing` names no area any more: a ring belongs to a person (K18 LLD 2).
- Questions to K03 can name the type of an action, for packages and for approvals.
- Questions to K03 name the action type of a package and the channel.
- `halt.Follower.InForce` returns the halts in force, with the time of their order, for a component that tells people about them.
- The stand-in for K14 can answer for a test that plays the rest of K14 as well (`Halts.Handlers`).
- Test tokens without a scope of their own have one of the form that K02 issues, `read:knowledge`.

### Fixed

- The issuer of `trusttest` answers as K02 does when it can remember no further proof of possession: `temporarily_unavailable`.
- A component without a current list of revocations asks K02 every two seconds for one, and not only every ten. K13 starts before K02, so after a start of everything it took no entry for up to ten seconds, and nothing worked.
- After an emergency rotation a component signs with the new key at once. Before, it named the locked one for up to a minute, and people read that the platform was paused or broken. While K18 has no new key, that is a halt (`halted.keys`), also when the halt of the old one has ended.
- A signature by a key that the component does not have yet is checked with newer keys before it is refused: access tokens, and everything that is checked with `keys.Service.Published`. K18 or K02 is asked ten times in a second at most, whatever names strangers invent, and nobody with a known key waits for that.
- A key set without a key to sign with is read again, and as long as there is none the component halts. Before, it called the answer of K18 unusable, for up to a minute.
- While K18 drops every call, only one attempt in seven seconds waits five seconds for it. Before, every caller did, one after the other, because the pause between two attempts began with the attempt.
- The stand-in for K02 gave a token for a step of a task plan five minutes, which every verifier refuses.
- A component finds its own entries also during the call of a person.
- Every unit of K02 and K14 can name the person of an entry, not only the one with the name of the component.
- The stand-ins for K13 and K18 say whether they work, for components that watch them.
- The stand-in for K13 fails with the codes of K13, such as `halted.log`, and not only with those that every component has.
- The stand-in for K18 has a key that exists only on request not before its component has asked for it.
- When the stand-in for K02 halts, it answers no question about people either.
