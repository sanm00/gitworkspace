"""Exercise install.sh against local make dist artifacts without using the network."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
RELEASE = Path(sys.argv.pop(1)).resolve()


class Installer(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name).resolve() / "test home"
        self.home.mkdir()
        self.env = dict(os.environ, HOME=str(self.home), FIXTURE=str(RELEASE),
                        PATH=str(self.home) + os.pathsep + os.environ["PATH"])
        for key in ("GWS_INSTALL_DIR", "GWS_VERSION", "CORRUPT"):
            self.env.pop(key, None)
        curl = self.home / "curl"
        curl.write_text("""#!/bin/sh
set -eu
while [ "$1" != -o ]; do shift; done
out=$2
url=$3
base=https://github.com/sanm00/gitworkspace/releases
tag=${FIXTURE##*/}
case "$url" in
    "$base/latest/download/SHA256SUMS") test -z "${GWS_VERSION:-}" ;;
    "$base/download/$tag/SHA256SUMS") test "$GWS_VERSION" = "$tag" ;;
    "$base/download/$tag/gws_${tag}_"*.tar.gz) ;;
    *) exit 22 ;;
esac
cp "$FIXTURE/${url##*/}" "$out"
if [ "${CORRUPT:-}" = yes ] && [ "${url##*.}" = gz ]; then
    echo corrupt >> "$out"
fi
""")
        curl.chmod(0o755)

    def install(self, **env):
        return subprocess.run(["sh"], cwd=self.home, env={**self.env, **env},
                              input=(ROOT / "install.sh").read_text(), text=True,
                              capture_output=True, timeout=30)

    def test_latest_and_offline_skill(self):
        result = self.install()
        self.assertEqual(result.returncode, 0, result.stderr)
        binary = self.home / ".local/bin/gws"
        dest = self.home / "custom skills"
        self.assertFalse(dest.exists())
        subprocess.run([binary, "skill", "install", dest], check=True, cwd=self.home,
                       env=dict(self.env, PATH=""))
        self.assertEqual((dest / "git-workspace/SKILL.md").read_bytes(),
                         (ROOT / "skills/git-workspace/SKILL.md").read_bytes())

    def test_pinned_version_and_failed_upgrade(self):
        dest = self.home / "custom bin"
        opts = dict(GWS_VERSION=RELEASE.name, GWS_INSTALL_DIR=str(dest))
        result = self.install(**opts)
        self.assertEqual(result.returncode, 0, result.stderr)
        binary = dest / "gws"
        before = binary.stat().st_ino
        result = self.install(**opts, CORRUPT="yes")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("SHA-256 mismatch", result.stderr)
        self.assertEqual(binary.stat().st_ino, before)
        self.assertEqual(list(dest.iterdir()), [binary])

    def test_existing_binary_symlink_is_preserved(self):
        original = self.home / "other tool"
        original.write_text("keep")
        binary = self.home / "gws"
        binary.symlink_to(original)
        result = self.install(GWS_INSTALL_DIR=str(self.home))
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(binary.is_symlink())
        self.assertEqual(original.read_text(), "keep")


if __name__ == "__main__":
    unittest.main(verbosity=2)
