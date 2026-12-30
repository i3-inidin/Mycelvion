-- The switches of the features whose use may be legally restricted (K18 LLD part 2, 3 and 4.5). Rows of
-- switch_change and switch_state are never altered and never deleted: they are the history.

-- How far the state has come. Whoever changes something locks the only row until the end.
CREATE TABLE switchboard (
    only_row          boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    -- Version and features of the newest catalogue that a release has brought; empty before the first.
    catalogue_version text        NOT NULL DEFAULT '',
    known_features    text[]      NOT NULL DEFAULT '{}',
    -- Time of the newest entry of the evidence chain that K18 has looked at.
    compared          timestamptz NOT NULL DEFAULT 'epoch'
);
INSERT INTO switchboard DEFAULT VALUES;

-- One change in the installation, as its entry k18.feature has it.
CREATE TABLE switch_change (
    version           bigint      PRIMARY KEY CHECK (version > 0),
    -- Place of the entry in the evidence chain. No entry is taken over twice.
    evidence_sequence bigint      NOT NULL UNIQUE,
    evidence_hash     text        NOT NULL,
    kind              text        NOT NULL CHECK (kind IN ('added', 'activated', 'deactivated')),
    feature           text        NOT NULL,
    changed           timestamptz NOT NULL,
    -- The warning a person has confirmed and the jurisdictions they have considered.
    warning_hash      text,
    jurisdictions     text[]
);

-- State of a feature in an area from a change on. The newest one counts; without one the feature is off.
CREATE TABLE switch_state (
    feature text   NOT NULL,
    area    text   NOT NULL,
    version bigint NOT NULL REFERENCES switch_change,
    state   text   NOT NULL CHECK (state IN ('on', 'off')),
    PRIMARY KEY (feature, area, version)
);
