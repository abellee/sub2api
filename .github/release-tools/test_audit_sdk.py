import base64
import gzip
import hashlib
import io
from pathlib import Path
import struct
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch

from audit_sdk import MAX_PARTS, main, restore


class PrivateSDKRestoreTest(unittest.TestCase):
    def test_cli_restores_all_secret_parts(self):
        commit, archive, expected = self.fixture()
        encoded = self.encoded(commit, archive)
        for count in (6, 7, 9, 10, 11, 14, MAX_PARTS):
            with self.subTest(parts=count), tempfile.TemporaryDirectory() as directory:
                size = (len(encoded) + count - 1) // count
                parts = {'AUDIT_SDK_BUNDLE' if i == 0 else f'AUDIT_SDK_BUNDLE_PART{i + 1}':
                         encoded[i * size:(i + 1) * size] for i in range(count)}
                target = Path(directory) / 'sdk'
                with patch('audit_sdk.sys.argv', ['audit_sdk.py', 'restore']), \
                     patch('audit_sdk.expected_commit', return_value=expected), \
                     patch('audit_sdk.SDK_PATH', str(target)), \
                     patch.dict('os.environ', parts, clear=True):
                    main()
                self.assertIn('module test.example/sdk', (target / 'go.mod').read_text())

    def fixture(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            subprocess.run(['git', 'init', '-q', str(root)], check=True)
            (root / 'go.mod').write_text('module test.example/sdk\n\ngo 1.26.5\n')
            subprocess.run(['git', '-C', str(root), 'add', '--all'], check=True)
            subprocess.run(['git', '-C', str(root), '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.test',
                            'commit', '-qm', 'SDK fixture'], check=True)
            commit = subprocess.check_output(['git', '-C', str(root), 'cat-file', 'commit', 'HEAD'])
            archive = subprocess.check_output(['git', '-C', str(root), 'archive', '--format=tar', 'HEAD'])
        expected = hashlib.sha1(b'commit ' + str(len(commit)).encode() + b'\0' + commit).hexdigest()
        return commit, archive, expected

    def encoded(self, commit, archive):
        return base64.b64encode(gzip.compress(struct.pack('>I', len(commit)) + commit + archive)).decode()

    def test_exact_snapshot_is_restored_without_git_metadata(self):
        commit, archive, expected = self.fixture()
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'sdk'
            restore(self.encoded(commit, archive), expected, target)
            self.assertIn('module test.example/sdk', (target/'go.mod').read_text())
            self.assertFalse((target/'.git').exists())

    def test_wrong_revision_cannot_replace_pin(self):
        commit, archive, _ = self.fixture()
        with self.assertRaisesRegex(ValueError, 'gitlink'):
            restore(self.encoded(commit, archive), '0'*40, Path('unused'))

    def test_modified_source_tree_is_rejected(self):
        commit, _, expected = self.fixture()
        stream = io.BytesIO()
        with tarfile.open(fileobj=stream, mode='w') as archive:
            item = tarfile.TarInfo('go.mod')
            item.size = 7
            archive.addfile(item, io.BytesIO(b'changed'))
        with tempfile.TemporaryDirectory() as directory, self.assertRaisesRegex(ValueError, 'source tree'):
            restore(self.encoded(commit, stream.getvalue()), expected, Path(directory)/'sdk')

    def test_path_escape_and_links_are_rejected(self):
        commit, _, expected = self.fixture()
        for name, kind in [('../escape', tarfile.REGTYPE), ('escape', tarfile.SYMTYPE), ('.git/config', tarfile.REGTYPE)]:
            with self.subTest(name=name):
                stream = io.BytesIO()
                with tarfile.open(fileobj=stream, mode='w') as archive:
                    item = tarfile.TarInfo(name)
                    item.type = kind
                    archive.addfile(item)
                with tempfile.TemporaryDirectory() as directory, self.assertRaisesRegex(ValueError, 'Unsafe|regular files'):
                    restore(self.encoded(commit, stream.getvalue()), expected, Path(directory)/'sdk')

    def test_missing_secret_and_existing_checkout_are_rejected(self):
        commit, archive, expected = self.fixture()
        with self.assertRaisesRegex(ValueError, 'Missing private SDK secret'):
            restore('', expected, Path('unused'))
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory)
            (target/'keep').write_text('existing')
            with self.assertRaisesRegex(ValueError, 'overwrite'):
                restore(self.encoded(commit, archive), expected, target)
            self.assertEqual((target/'keep').read_text(), 'existing')


if __name__ == '__main__':
    unittest.main()
