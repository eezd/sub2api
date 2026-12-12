import argparse
import fnmatch
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW_ARCHIVE = ROOT / '.github/workflow-archive/legacy-github-actions'
# New v2.28.7+1 upstream workflows are inert, byte-for-byte historical archives,
# not part of the older archived release trigger simulation below.
UPSTREAM_ARCHIVE_SHA256 = {
    'oauth-pool-evidence.yml': 'be371803565886859ba3425f5c809c28b52710f5664dc0abeb6b7811364a1f11',
    'protocol-regressions.yml': '9dea64978d0f4408e99144160ae7d7ee5bb02a67ccedec1eaeff39dba10a75b3',
    'upstream-balance-recovery-screenshots.yml': 'fb076120032470572740f6e66b8750ac7e867ec07ebd3467106d77e355423a19',
    'video-task-evidence.yml': '7191baba498efb36a4eb16f63ff93585d2f31f1cf3344af3eaa1e4bd3bc372e0',
}
spec = importlib.util.spec_from_file_location('release_matrix', Path(__file__).with_name('release_matrix.py'))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseWorkflowTest(unittest.TestCase):
    def setUp(self):
        # BaseLoader follows Actions' string keys (PyYAML 1.1 otherwise reads on as True).
        self.workflows = {
            path.name: yaml.load(path.read_text(), Loader=yaml.BaseLoader)
            for path in WORKFLOW_ARCHIVE.glob('*.yml')
        }

    def test_branch_push_starts_nothing_and_custom_tag_starts_only_release(self):
        def triggered(kind, ref):
            result = []
            for name, workflow in self.workflows.items():
                if name in UPSTREAM_ARCHIVE_SHA256:
                    continue
                events = workflow['on']
                if 'push' not in events:
                    continue
                filters = events['push'] or {}
                if kind not in filters and ({'branches', 'tags'} & filters.keys()):
                    continue
                if kind in filters and not any(fnmatch.fnmatchcase(ref, pattern) for pattern in filters[kind]):
                    continue
                result.append(name)
            return result

        self.assertEqual(triggered('branches', 'production'), [])
        self.assertEqual(triggered('tags', 'v2.16.0-custom.1'), ['release.yml'])
        self.assertEqual(triggered('tags', 'v2.16.0'), [])

    def test_upstream_workflows_remain_inert_exact_archives(self):
        active = ROOT / '.github/workflows'
        self.assertEqual(list(active.rglob('*.yml')) + list(active.rglob('*.yaml')), [])
        for name, expected in UPSTREAM_ARCHIVE_SHA256.items():
            with self.subTest(workflow=name):
                self.assertEqual(hashlib.sha256((WORKFLOW_ARCHIVE / name).read_bytes()).hexdigest(), expected)
                self.assertFalse((active / name).exists())

    def test_release_builds_require_all_checks_on_selected_commit(self):
        workflow = self.workflows['release.yml']
        jobs = workflow['jobs']
        validations = {'ci', 'security', 'caddy', 'fullapp', 'account-performance', 'key-risk', 'vip-credit'}
        for name in validations:
            job = jobs[name]
            callee = self.workflows[Path(job['uses']).name]
            self.assertIn('workflow_call', callee['on'])
            self.assertEqual(job['needs'], 'prepare')
            self.assertEqual(job['with']['source_sha'], '${{ needs.prepare.outputs.sha }}')
            for check_name, check in callee['jobs'].items():
                checkouts = [s for s in check['steps'] if s.get('uses', '').startswith('actions/checkout@')]
                if name == 'ci' and check_name == 'test':
                    self.assertEqual(set(check['needs']), {'changes', 'unit-test', 'integration-test'})
                    self.assertTrue(any('Require all selected test jobs' == s.get('name') for s in check['steps']))
                    continue
                self.assertTrue(checkouts)
                for checkout in checkouts:
                    self.assertIn(checkout['with']['ref'], (
                        '${{ inputs.source_sha || github.sha }}',
                        '${{ inputs.source_sha || github.event.pull_request.head.sha || github.sha }}',
                    ))
            expected_sha = callee.get('env', {}).get('EXPECTED_HEAD_SHA')
            if expected_sha is not None:
                self.assertEqual(expected_sha,
                                 '${{ inputs.source_sha || github.event.pull_request.head.sha || github.sha }}')

        def dependencies(name):
            needs = jobs[name].get('needs', [])
            if isinstance(needs, str):
                needs = [needs]
            return set(needs).union(*(dependencies(need) for need in needs))

        for name in ('build-frontend', 'build-binaries', 'build-reauth-runtime', 'release'):
            self.assertTrue(validations <= dependencies(name), name)
        self.assertTrue(any('upstream_release.verify_artifacts(' in step.get('run', '')
                            for step in jobs['release']['steps']))
    def test_release_grants_permissions_requested_by_reusable_checks(self):
        workflow = self.workflows['release.yml']
        levels = {'none': 0, 'read': 1, 'write': 2}
        for name, job in workflow['jobs'].items():
            if not job.get('uses', '').startswith('./.github/workflows/'):
                continue
            caller = job.get('permissions', workflow['permissions'])
            callee = self.workflows[Path(job['uses']).name]
            for scope, level in callee.get('permissions', {}).items():
                self.assertGreaterEqual(levels[caller.get(scope, 'none')], levels[level],
                                        f'{name} does not grant {scope}: {level}')

    def test_reusable_checks_have_distinct_concurrency_groups(self):
        checks = self.workflows['release.yml']['jobs']
        groups = [self.workflows[Path(checks[name]['uses']).name]['concurrency']['group']
                  for name in ('ci', 'security', 'caddy', 'fullapp', 'vip-credit')]
        self.assertEqual(len(groups), len(set(groups)))


class ReleaseMatrixTest(unittest.TestCase):
    def setUp(self):
        self.previous = Path.cwd()
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        os.chdir(self.temp.name)
        self.addCleanup(os.chdir, self.previous)
        for name in ('.goreleaser.yaml', '.goreleaser.simple.yaml'):
            shutil.copyfile(ROOT / name, name)
        Path('backend/cmd/server').mkdir(parents=True)
        release.VERSION_FILE.write_text('9.8.7\n')

    def fixture_artifacts(self, simple=False):
        directory = Path('release-input')
        directory.mkdir()
        for target in release.targets(simple):
            name = release.archive_name('9.8.7', target)
            archive = directory / name
            if target['goos'] == 'linux':
                with tarfile.open(archive, 'w:gz') as out:
                    info = tarfile.TarInfo('sub2api')
                    info.size = 7
                    info.mode = 0o755
                    out.addfile(info, io.BytesIO(b'fixture'))
            else:
                archive.write_bytes(b'fixture archive')
            metadata = {'version': '9.8.7', 'sha': 'a' * 40, 'target': target,
                        'archive': name, 'sha256': release.sha256(archive)}
            (directory / f"manifest-{target['goos']}-{target['goarch']}.json").write_text(json.dumps(metadata))
        return argparse.Namespace(input='release-input', version='9.8.7', sha='a' * 40, simple=simple, output='contexts')

    def test_full_and_simple_matrix_match_existing_targets(self):
        full = release.targets()
        self.assertEqual(len(full), 5)
        self.assertNotIn({'goos': 'windows', 'goarch': 'arm64'}, full)
        self.assertEqual(release.targets(True), [{'goos': 'linux', 'goarch': 'amd64'}])

    def test_leaf_keeps_packaging_and_selects_only_one_target(self):
        original = release.config()
        release.generate_config(argparse.Namespace(mode='build', simple=False, goos='darwin', goarch='arm64', output='leaf.yaml'))
        leaf = yaml.safe_load(Path('leaf.yaml').read_text())
        self.assertEqual(leaf['builds'][0]['goos'], ['darwin'])
        self.assertEqual(leaf['builds'][0]['goarch'], ['arm64'])
        self.assertEqual(leaf['builds'][0]['ignore'], [])
        self.assertEqual(leaf['archives'], original['archives'])
        self.assertEqual(leaf['release'], original['release'])
        self.assertFalse(leaf['dockers'])
        self.assertIn('{{ .Env.RELEASE_DATE }}', '\n'.join(leaf['builds'][0]['ldflags']))

    def test_publication_config_has_no_compilation_or_docker_work(self):
        for simple in (False, True):
            with self.subTest(simple=simple):
                original = release.config(simple)
                release.generate_config(argparse.Namespace(mode='publish', simple=simple, prerelease=None, output='publisher.yaml'))
                data = yaml.safe_load(Path('publisher.yaml').read_text())
                self.assertTrue(data['builds'][0]['skip'])
                self.assertFalse(data['archives'])
                self.assertFalse(data['dockers'])
                self.assertEqual(data['release']['header'], original['release']['header'])
                self.assertEqual(data['release']['footer'], original['release']['footer'])
                if simple:
                    self.assertTrue(data['checksum']['disable'])
                    self.assertTrue(data['release']['skip_upload'])
                else:
                    self.assertEqual(data['checksum']['extra_files'], data['release']['extra_files'])

    def test_collect_and_verify_hash_and_source_binding(self):
        args = self.fixture_artifacts()
        release.verify(args)
        file = next(Path(args.input).glob('*.tar.gz'))
        file.write_bytes(b'corrupted')
        with self.assertRaisesRegex(ValueError, 'checksum mismatch'):
            release.verify(args)

    def test_missing_extra_and_wrong_commit_artifacts_are_rejected(self):
        args = self.fixture_artifacts(True)
        args.sha = 'b' * 40
        with self.assertRaises(ValueError):
            release.verify(args)
        args.sha = 'a' * 40
        Path('release-input/unexpected').write_text('not an asset')
        with self.assertRaises(ValueError):
            release.verify(args)
        Path('release-input/unexpected').unlink()
        next(Path('release-input').glob('*.tar.gz')).unlink()
        with self.assertRaises(FileNotFoundError):
            release.verify(args)

    def test_linux_context_preserves_binary_executable_mode(self):
        args = self.fixture_artifacts()
        Path('Dockerfile.goreleaser').write_text('FROM scratch\nCOPY sub2api /sub2api\n')
        Path('deploy').mkdir()
        Path('deploy/docker-entrypoint.sh').write_text('#!/bin/sh\nexec /app/sub2api\n')
        Path('backend/resources').mkdir()
        Path('backend/resources/data').write_text('fixture')
        Path('THIRD_PARTY_NOTICES.md').write_text('BEpusdt collection engine notices\n')
        Path('LICENSES').mkdir()
        Path('LICENSES/BEpusdt-GPL-3.0.txt').write_text('BEpusdt GPL-3.0 license fixture\n')
        release.contexts(args)
        for arch in ('amd64', 'arm64'):
            binary = Path('contexts') / arch / 'sub2api'
            self.assertEqual(binary.read_bytes(), b'fixture')
            self.assertEqual(binary.stat().st_mode & 0o777, 0o755)
            context = binary.parent
            self.assertEqual((context / 'THIRD_PARTY_NOTICES.md').read_text(), Path('THIRD_PARTY_NOTICES.md').read_text())
            self.assertEqual((context / 'LICENSES/BEpusdt-GPL-3.0.txt').read_text(), Path('LICENSES/BEpusdt-GPL-3.0.txt').read_text())

    def test_tag_push_requires_committed_version_to_match_tag(self):
        release.VERSION_FILE.write_text('9.8.6\n')
        args = argparse.Namespace(ref='v9.8.7', dry_run=False, simple=False, allow_version_mismatch=False)
        with patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            with self.assertRaisesRegex(ValueError, "is '9.8.6', expected '9.8.7'"):
                release.plan(args)

    def test_manual_release_of_older_tag_warns_and_uses_tag_version(self):
        release.VERSION_FILE.write_text('9.8.6\n')
        args = argparse.Namespace(ref='v9.8.7', dry_run=False, simple=False, allow_version_mismatch=True)
        with patch.dict(os.environ, {'GITHUB_OUTPUT': 'outputs'}), patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            release.plan(args)
        output = dict(line.split('=', 1) for line in Path('outputs').read_text().splitlines())
        self.assertEqual(output['version'], '9.8.7')
        self.assertEqual(release.VERSION_FILE.read_text(), '9.8.7\n')

    def test_plan_requires_a_tag_for_publication(self):
        args = argparse.Namespace(ref='main', dry_run=False, simple=False, allow_version_mismatch=False)
        with patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            with self.assertRaisesRegex(ValueError, 'version tag'):
                release.plan(args)
        args.ref = 'v9.8.7'
        with patch.object(subprocess, 'check_output', side_effect=['a' * 40 + '\n', 'b' * 40 + '\n']):
            with self.assertRaisesRegex(ValueError, 'does not match'):
                release.plan(args)

    def test_dry_run_plan_resolves_matrix_without_a_new_tag(self):
        with patch.dict(os.environ, {'GITHUB_OUTPUT': 'outputs', 'GITHUB_REPOSITORY_OWNER': 'ExampleOwner'}), patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            release.plan(argparse.Namespace(ref='feature/matrix', dry_run=True, simple=False))
        output = dict(line.split('=', 1) for line in Path('outputs').read_text().splitlines())
        self.assertEqual(output['dry_run'], 'true')
        self.assertEqual(output['owner_lower'], 'exampleowner')
        self.assertEqual(len(json.loads(output['matrix'])['include']), 5)

    def test_docker_commands_do_not_publish_during_dry_run(self):
        fake_bin = Path('bin')
        fake_bin.mkdir()
        docker = fake_bin / 'docker'
        docker.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$DOCKER_LOG"\n')
        docker.chmod(0o755)
        env = {**os.environ, 'PATH': str(fake_bin.resolve()) + os.pathsep + os.environ['PATH'],
               'DOCKER_LOG': str(Path('docker.log').resolve()), 'RUNNER_TEMP': self.temp.name,
               'RELEASE_VERSION': '9.8.7', 'RELEASE_SHA': 'a' * 40, 'GITHUB_REPOSITORY': 'ExampleOwner/sub2api',
               'DRY_RUN': 'true', 'SIMPLE_RELEASE': 'false', 'DOCKERHUB_USERNAME': 'skip'}
        subprocess.run(['bash', str(ROOT / '.github/release-tools/release-images.sh')], env=env, check=True)
        log = Path('docker.log').read_text()
        self.assertEqual(log.count('buildx build'), 2)
        self.assertIn('linux/arm64', log)
        self.assertNotIn('--push', log)
        self.assertNotIn('imagetools', log)
        self.assertNotIn('skip/sub2api', log)
        self.assertIn('ghcr.io/exampleowner/sub2api', log)


    def test_published_full_and_simple_image_tags(self):
        fake_bin = Path('bin')
        fake_bin.mkdir()
        docker = fake_bin / 'docker'
        docker.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$DOCKER_LOG"\n')
        docker.chmod(0o755)
        for simple in (False, True):
            with self.subTest(simple=simple):
                log_path = Path(f'docker-{simple}.log').resolve()
                env = {**os.environ, 'PATH': str(fake_bin.resolve()) + os.pathsep + os.environ['PATH'],
                       'DOCKER_LOG': str(log_path), 'RUNNER_TEMP': self.temp.name,
                       'RELEASE_VERSION': '9.8.7', 'RELEASE_SHA': 'a' * 40, 'GITHUB_REPOSITORY': 'ExampleOwner/sub2api',
                       'DRY_RUN': 'false', 'SIMPLE_RELEASE': str(simple).lower(), 'DOCKERHUB_USERNAME': 'fixturehub'}
                subprocess.run(['bash', str(ROOT / '.github/release-tools/release-images.sh')], env=env, check=True)
                log = log_path.read_text()
                self.assertIn('--push', log)
                self.assertEqual(log.count('buildx build'), 1 if simple else 2)
                if simple:
                    self.assertNotIn('fixturehub', log)
                    self.assertNotIn('imagetools', log)
                    self.assertIn('ghcr.io/exampleowner/sub2api:latest', log)
                else:
                    self.assertEqual(log.count('imagetools create'), 2)
                    self.assertIn('fixturehub/sub2api:9.8', log)
                    self.assertIn('ghcr.io/exampleowner/sub2api:9', log)



    def test_prerelease_plan_and_image_tags_are_isolated(self):
        release.VERSION_FILE.write_text('9.8.7-rc.1\n')
        with patch.dict(os.environ, {'GITHUB_OUTPUT': 'outputs'}), patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            release.plan(argparse.Namespace(ref='feature/rc', dry_run=True, simple=False))
        output = dict(line.split('=', 1) for line in Path('outputs').read_text().splitlines())
        self.assertEqual(output['prerelease'], 'true')
        fake_bin = Path('bin')
        fake_bin.mkdir()
        docker = fake_bin / 'docker'
        docker.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$DOCKER_LOG"\n')
        docker.chmod(0o755)
        for simple in (False, True):
            with self.subTest(simple=simple):
                log_path = Path(f'rc-{simple}.log').resolve()
                env = {**os.environ, 'PATH': str(fake_bin.resolve()) + os.pathsep + os.environ['PATH'],
                       'DOCKER_LOG': str(log_path), 'RUNNER_TEMP': self.temp.name,
                       'RELEASE_VERSION': '9.8.7-rc.1', 'RELEASE_SHA': 'a' * 40, 'GITHUB_REPOSITORY': 'ExampleOwner/sub2api',
                       'DRY_RUN': 'false', 'SIMPLE_RELEASE': str(simple).lower(), 'DOCKERHUB_USERNAME': 'fixturehub'}
                subprocess.run(['bash', str(ROOT / '.github/release-tools/release-images.sh')], env=env, check=True)
                log = log_path.read_text()
                self.assertIn('--push', log)
                self.assertIn(':9.8.7-rc.1', log)
                self.assertNotIn(':latest', log)
                self.assertNotRegex(log, r':9(?:\.8)?(?:\s|$)')
        workflow = yaml.safe_load((WORKFLOW_ARCHIVE / 'release.yml').read_text())
        # Both stable and prerelease tags must already contain VERSION; no
        # post-release writer may mutate the default branch.
        self.assertNotIn("sync-version-file", workflow["jobs"])
        notification = next(step for step in workflow['jobs']['release']['steps'] if step.get('name') == 'Send Telegram Notification')
        self.assertIn("prerelease != 'true'", notification['if'])

    def test_custom_version_is_a_stable_release(self):
        release.VERSION_FILE.write_text('9.8.7-custom.2\n')
        with patch.dict(os.environ, {'GITHUB_OUTPUT': 'outputs'}), patch.object(subprocess, 'check_output', return_value='a' * 40 + '\n'):
            release.plan(argparse.Namespace(ref='feature/custom', dry_run=True, simple=False))
        output = dict(line.split('=', 1) for line in Path('outputs').read_text().splitlines())
        self.assertEqual(output['prerelease'], 'false')
        release.generate_config(argparse.Namespace(mode='publish', simple=True, prerelease='false', output='publisher.yaml'))
        self.assertEqual(yaml.safe_load(Path('publisher.yaml').read_text())['release']['prerelease'], 'false')
        fake_bin = Path('bin')
        fake_bin.mkdir()
        docker = fake_bin / 'docker'
        docker.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$DOCKER_LOG"\n')
        docker.chmod(0o755)
        log_path = Path('custom.log').resolve()
        env = {**os.environ, 'PATH': str(fake_bin.resolve()) + os.pathsep + os.environ['PATH'],
               'DOCKER_LOG': str(log_path), 'RUNNER_TEMP': self.temp.name,
               'RELEASE_VERSION': '9.8.7-custom.2', 'RELEASE_SHA': 'a' * 40, 'GITHUB_REPOSITORY': 'ExampleOwner/sub2api',
               'DRY_RUN': 'false', 'SIMPLE_RELEASE': 'true', 'DOCKERHUB_USERNAME': 'skip'}
        subprocess.run(['bash', str(ROOT / '.github/release-tools/release-images.sh')], env=env, check=True)
        log = log_path.read_text()
        self.assertIn('ghcr.io/exampleowner/sub2api:9.8.7-custom.2', log)
        self.assertIn('ghcr.io/exampleowner/sub2api:latest', log)

    def test_release_announcement_requires_explicit_opt_in(self):
        workflow = yaml.safe_load((WORKFLOW_ARCHIVE / 'release.yml').read_text())
        trigger = workflow.get('on', workflow.get(True))
        self.assertIs(trigger['workflow_dispatch']['inputs']['notify_release']['default'], False)
        step = next(step for step in workflow['jobs']['release']['steps'] if step.get('name') == 'Send Telegram Notification')
        self.assertIn('inputs.notify_release == true', step['if'])


if __name__ == '__main__':
    unittest.main()
