"""Tests which parts of the supply chain a change is looked at for."""

import unittest

from targets import chosen, images_in, programs_of

SERVICES = ["services/k03-decision", "services/k13-evidence"]
OLD, NEW = "nats:2.0@sha256:" + "0" * 64, "nats:2.1@sha256:" + "1" * 64


def targets(*changed: str, programs: tuple[str, ...] = (OLD,)) -> list[str]:
    """Return the targets of a change whose base named the old program."""
    return chosen(list(changed), SERVICES, set(programs), {OLD})


class Targets(unittest.TestCase):
    """What a change is looked at for."""

    def test_a_change_of_our_own_code_needs_no_scan(self) -> None:
        self.assertEqual(targets("services/k03-decision/src/main.go", "docs/glossary.md"), [])

    def test_lock_files_and_actions_are_in_the_scan_of_the_repository(self) -> None:
        for path in (
            "libs/go-store/go.sum", "services/k18-keys/Cargo.lock", "libs/ts-k01-api/pnpm-lock.yaml",
            ".github/workflows/units.yml", "tools/rust/deny.toml",
        ):  # fmt: skip
            with self.subTest(path=path):
                self.assertEqual(targets(path), ["repository"])

    def test_another_base_needs_every_image(self) -> None:
        self.assertEqual(targets("tools/containers/go.Dockerfile"), SERVICES)
        self.assertEqual(targets("services/k13-evidence/Dockerfile"), ["services/k13-evidence"])

    def test_a_program_is_looked_at_when_its_pin_changes(self) -> None:
        self.assertEqual(targets("tools/stand/src/containers/compose.go"), [])
        self.assertEqual(targets("tools/stand/src/containers/compose.go", programs=(NEW,)), [NEW])

    def test_an_image_is_found_wherever_its_name_is_split(self) -> None:
        name, digest = NEW.split("@")
        self.assertEqual(images_in(f'"image": "{OLD}",\nFROM {NEW} AS build'), [OLD, NEW])
        self.assertEqual(images_in(f'image = "{name}" +\n\t\t"@{digest}"'), [NEW])
        self.assertEqual(images_in(f'"example.org/cache:1.0@{digest}"'), [])
        with self.assertRaisesRegex(ValueError, "without the name"):
            images_in(f'image = name + "@{digest}"')

    def test_the_bases_of_our_own_images_are_no_programs(self) -> None:
        programs, pinned = (
            {image.split(":")[0] for image in programs_of("HEAD", with_bases=each)} for each in (False, True)
        )
        for base in ("golang", "node", "rust"):
            with self.subTest(base=base):
                self.assertNotIn(base, programs)
                self.assertIn(base, pinned)

    def test_another_rule_applies_to_everything(self) -> None:
        self.assertEqual(targets("tools/supply-chain/exceptions.toml"), ["repository", *SERVICES, OLD])


if __name__ == "__main__":
    unittest.main()
