"""Offline lifecycle and TLS isolation tests for scripts/release_build.py."""
import ast
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import MagicMock, patch

import release_build


class BuildReleaseScriptTests(unittest.TestCase):
    def test_summary_only_prints_timings(self):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / 'candidate.log'
            log.write_bytes(b'release-stage backend-unit pass 677\n::error::ignored\n'
                            b'release-stage frontend fail 1::error::invalid\n')
            console = io.StringIO()
            with redirect_stdout(console):
                release_build.stage_summary(log)
            self.assertEqual(console.getvalue(), 'Candidate: release-stage backend-unit pass 677\n')

    def test_fixed_git_resources_match_exactly(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            git = ['git', '-C', directory]
            subprocess.run([*git, 'init', '-q'], check=True)
            resource = root / 'backend/resources/model/file.json'
            resource.parent.mkdir(parents=True)
            resource.write_bytes(b'fixed')
            subprocess.run([*git, 'add', 'backend'], check=True)
            tree = subprocess.check_output([*git, 'write-tree'], text=True).strip()
            resource.write_bytes(b'changed')
            for case, entries in [('ok', ['file']), ('missing', []), ('extra', ['file', 'other']),
                                  ('duplicate', ['file', 'file'])]:
                with self.subTest(case=case), patch.object(release_build, 'ROOT', root):
                    target = root / case
                    with tarfile.open(root / 'package.tar', 'w') as package:
                        for name in entries:
                            member = tarfile.TarInfo(f'pkg/resources/model/{name}.json')
                            member.size = 5
                            package.addfile(member, io.BytesIO(b'fixed'))
                    with tarfile.open(root / 'package.tar') as package:
                        if case == 'ok':
                            release_build.copy_resources(tree, target, package, 'pkg')
                            self.assertEqual((target / 'model/file.json').read_bytes(), b'fixed')
                        else:
                            with self.assertRaisesRegex(ValueError, 'resources'):
                                release_build.copy_resources(tree, target, package, 'pkg')

    def test_unit_and_integration_budgets_keep_all_checks_and_stop_on_failure(self):
        script = (Path(__file__).resolve().parent / 'build-release.sh').read_text()
        # Intercept commands, not the script: no source copy, installs, or services.
        stubs = r'''
mkdir() { :; }
cp() { :; }
cd() { :; }
node() { :; }
go() { :; }
docker() { :; }
redis-server() { :; }
jq() { :; }
curl() { :; }
golangci-lint() { :; }
timeout() { if [[ $FAIL_TARGET == preflight ]]; then return 37; fi; }
bash() { echo lint; }
pnpm() { if [[ $1 == --version ]]; then echo 9.15.9; else echo "pnpm $*"; fi; }
make() {
    [[ $GOFLAGS == -p=1 && $GOMAXPROCS == 3 && $GOMEMLIMIT == 7GiB && $NODE_OPTIONS == --max-old-space-size=6144 ]] || return 38
    echo "make $*"
    for arg in "$@"; do
        if [[ "$arg" == "$FAIL_TARGET" ]]; then return 37; fi
    done
}
'''
        for target in ('preflight', 'test-frontend', 'test-unit', 'test-integration'):
            with self.subTest(target=target):
                result = subprocess.run(['/bin/bash', '-c', stubs + script],
                                        env={'PATH': os.defpath, 'FAIL_TARGET': target,
                                             'DOCKER_HOST': 'tcp://docker:2376', 'DOCKER_TLS_VERIFY': '1'},
                                        text=True, capture_output=True, timeout=10)
                self.assertEqual(result.returncode, 37, result.stdout + result.stderr)
                lines = result.stdout.splitlines()
                self.assertIn(' fail ', result.stdout)
                self.assertNotIn('release-stage frontend-build', result.stdout)
                self.assertNotIn('release-stage package', result.stdout)
                if target == 'preflight':
                    self.assertNotIn('frontend-install', result.stdout)
                    self.assertNotIn('backend-unit', result.stdout)
                if target == 'test-frontend':
                    self.assertNotIn('backend-unit', result.stdout)
                if target in ('test-unit', 'test-integration'):
                    self.assertLess(result.stdout.index('frontend-check pass'), result.stdout.index('backend-unit start'))
                if target != 'test-integration':
                    self.assertNotIn('lint', lines)
                else:
                    for cmd in ('pnpm --dir frontend install --frozen-lockfile', 'make test-frontend',
                                'make -C backend test-unit TEST_FLAGS=-timeout=30m'):
                        self.assertLess(lines.index(cmd), lines.index('lint'))
                    self.assertIn('make -C backend test-integration TEST_FLAGS=-timeout=30m', lines)


class ReleaseBuildTests(unittest.TestCase):
    PREFIX = 'sub2api-release-123-1'
    RECORD = dict(version='20250301-aaaaaaaa', source_sha='a' * 40,
                  source_branch='dev', previous_tag=None, built_at='2025-03-01T00:00:00Z')

    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        for relative in ('deploy/Dockerfile.release-builder', 'Dockerfile.goreleaser',
                         'deploy/docker-entrypoint.sh', 'backend/resources/fixture',
                         'THIRD_PARTY_NOTICES.md', 'LICENSES/BEpusdt-GPL-3.0.txt'):
            target = self.root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text('COPY sub2api /app/sub2api\n' if relative == 'Dockerfile.goreleaser' else 'fixture\n')
        (self.root / 'deploy/docker-entrypoint.sh').chmod(0o755)
        self.context_modes = None
        self.output = self.root / 'output'
        self.output.mkdir()
        self.events = []
        self.failure = None
        self.candidate_log = b''
        self.archive_output = io.BytesIO(b'fixed source archive')
        self.archive = MagicMock()
        self.archive.stdout = self.archive_output
        self.archive.__enter__.return_value = self.archive
        self.archive.wait.return_value = 0
        self.certificates = None
        self.scratch = None
        self.enterContext(patch.dict(os.environ, {'DOCKER_HOST': 'tcp://docker:2376', 'DOCKER_TLS_VERIFY': '1',
                                                  'DOCKER_CERT_PATH': '/fixture/parent-certs',
                                                  'GITEA_RELEASE_TOKEN': 'synthetic-publisher-secret'}, clear=True))
        os.environ.update(RUNNER_TEMP=str(self.root), CI_RUN_ID='123', CI_RUN_ATTEMPT='1')
        (self.root / 'sub2api-build-engine-123-1/docker').mkdir(parents=True, mode=0o700)
        self.enterContext(patch.object(release_build, 'ROOT', self.root))
        self.enterContext(patch.object(release_build, 'run', side_effect=self.command))
        self.enterContext(patch.object(release_build.subprocess, 'run', side_effect=self.process))
        self.pipe = self.enterContext(patch.object(release_build.subprocess, 'Popen', return_value=self.archive))
        self.enterContext(patch.object(release_build, 'cleanup', side_effect=lambda *args: self.events.append(('cleanup', args))))
        self.ready = self.enterContext(patch.object(release_build, 'wait_for'))
        self.enterContext(patch.object(release_build, 'copy_artifact', side_effect=self.artifact))
        self.enterContext(patch.object(release_build, 'ensure_amd64_index'))
        self.enterContext(patch.object(release_build, 'oci_image', return_value={'ref': 'fixture'}))

    def maybe_fail(self, stage, args):
        if self.failure == stage:
            raise subprocess.CalledProcessError(1, args)

    def command(self, *args):
        self.events.append(('run', args))
        if args[0] == 'git' and args[3] == 'ls-tree':
            self.assertEqual(args[5], self.RECORD['source_sha'])
            return '100644 blob ' + 'b' * 40 + '\tbackend/resources/fixture\0'
        if args[:3] == ('docker', 'run', '-d') and release_build.TEST_DOCKER_IMAGE in args:
            self.maybe_fail('daemon-create', args)
        if args[:2] == ('docker', 'create'):
            self.maybe_fail('candidate-create', args)
        if args[:2] == ('docker', 'cp'):
            if args[2].startswith(self.PREFIX + '-docker:/certs/client/'):
                target = Path(args[3])
                self.scratch = target.parent.parent
                self.maybe_fail('daemon-cert-copy', args)
                self.assertEqual(stat.S_IMODE(target.parent.stat().st_mode), 0o700)
                self.assertEqual(stat.S_IMODE(target.parent.parent.stat().st_mode), 0o700)
                target.write_bytes(b'synthetic-task-certificate')
            elif args[3] == self.PREFIX + '-build:/work/test-docker-certs':
                self.maybe_fail('candidate-cert-copy', args)
                self.certificates = Path(args[2])
                self.scratch = self.certificates.parent
                self.assertEqual(stat.S_IMODE(self.certificates.stat().st_mode), 0o755)
                self.assertEqual({p.name for p in self.certificates.iterdir()}, {'ca.pem', 'cert.pem', 'key.pem'})
                for file in self.certificates.iterdir():
                    self.assertEqual(stat.S_IMODE(file.stat().st_mode), 0o444)
        if args[:3] == ('docker', 'context', 'create'):
            self.maybe_fail('context-create', args)
        if args[:2] == ('skopeo', 'copy'):
            self.maybe_fail('runtime-export', args)
        if args[:2] == ('docker', 'load'):
            self.maybe_fail('runtime-load', args)
        if args[:3] == ('docker', 'buildx', 'create'):
            self.maybe_fail('builder-create', args)
        return '0' if args[:2] == ('docker', 'inspect') else 'fixture'

    def process(self, args, **kwargs):
        self.events.append(('process', tuple(args)))
        if args[:3] == ['docker', 'cp', '-']:
            self.assertIs(kwargs['stdin'], self.archive_output)
            self.maybe_fail('source-copy', args)
        if args[0] == 'git' and args[3] == 'cat-file':
            kwargs['stdout'].write(b'candidate')
        if args[:3] == ['docker', 'buildx', 'build']:
            context = Path(args[-1])
            self.assertEqual((context / 'backend/resources/fixture').read_bytes(), b'candidate')
            self.context_modes = {name: stat.S_IMODE((context / name).stat().st_mode)
                                  for name in ('deploy/docker-entrypoint.sh', 'THIRD_PARTY_NOTICES.md')}
            self.maybe_fail('oci-build', args)
        if args[:2] == ['docker', 'run'] and '-version' in args:
            output = self.RECORD['version'] + ' ' + self.RECORD['source_sha']
            if self.failure == 'runtime-wrong-version':
                output = 'unexpected-version'
            elif self.failure == 'runtime-wrong-commit':
                output = self.RECORD['version'] + ' ' + 'b' * 40
            elif self.failure == 'runtime-timeout':
                raise subprocess.TimeoutExpired(args, 60)
            self.assertEqual(kwargs['timeout'], 60)
            self.assertNotIn('GITEA_RELEASE_TOKEN', kwargs['env'])
            return subprocess.CompletedProcess(args, int(self.failure == 'runtime-start'), stdout=output)
        if args[:3] == ['docker', 'start', '-a']:
            kwargs['stdout'].write(self.candidate_log)
        return subprocess.CompletedProcess(args, int(self.failure == 'candidate-start' and args[:3] == ['docker', 'start', '-a']))

    def artifact(self, _container, name, output, *_args):
        binary = b'fixture-linux-binary'
        if name.endswith('.tar.gz'):
            with tarfile.open(output, 'w:gz') as package:
                member = tarfile.TarInfo(name.removesuffix('.tar.gz') + '/sub2api')
                member.size = len(binary)
                package.addfile(member, io.BytesIO(binary))
                resource = tarfile.TarInfo(name.removesuffix('.tar.gz') + '/resources/fixture')
                resource.size = 9
                package.addfile(resource, io.BytesIO(b'candidate' if self.failure != 'resources' else b'different'))
        else:
            output.write_bytes(binary)

    def test_mismatched_resources_stop_before_buildx(self):
        self.failure = 'resources'
        with self.assertRaisesRegex(ValueError, 'resources differ'):
            self.build()
        self.assertFalse(any(args[:3] == ('docker', 'buildx', 'build') for _, args in self.events))

    def build(self):
        release_build.build(self.output, self.RECORD, '123-1')

    def test_success_uses_task_tls_daemon_and_copies_only_its_certificates(self):
        self.build()
        commands = [args for kind, args in self.events if kind != 'cleanup']
        daemon, = [args for args in commands if release_build.TEST_DOCKER_IMAGE in args]
        self.assertEqual(daemon, ('docker', 'run', '-d', '--name', self.PREFIX + '-docker',
                                 '--network', self.PREFIX, '--network-alias', 'docker', '--privileged',
                                 '-e', 'DOCKER_TLS_CERTDIR=/certs', '-v', '/certs', '-v', '/var/lib/docker',
                                 release_build.TEST_DOCKER_IMAGE))
        self.ready.assert_any_call('docker', 'exec', self.PREFIX + '-docker', 'sh', '-c',
                                   'test -s /certs/client/ca.pem && test -s /certs/client/cert.pem && '
                                   'test -s /certs/client/key.pem && docker --host unix:///var/run/docker.sock info >/dev/null')
        self.ready.assert_any_call('docker', 'exec', self.PREFIX + '-postgres', 'pg_isready',
                                   '-h', '127.0.0.1', '-U', 'sub2api')
        self.ready.assert_any_call('docker', 'exec', self.PREFIX + '-redis', 'redis-cli', 'ping')
        candidate, = [args for args in commands if args[:2] == ('docker', 'create')]
        for limit in ('--memory=10g', '--memory-swap=10g', '--cpus=3'):
            self.assertIn(limit, candidate)
        self.assertIn('--cap-drop=ALL', candidate)
        self.assertIn('--security-opt=no-new-privileges', candidate)
        self.assertNotIn('--privileged', candidate)
        self.assertNotIn('-v', candidate)
        self.assertEqual([candidate[i + 1] for i, arg in enumerate(candidate) if arg == '-e'], [
            'VERSION=' + self.RECORD['version'], 'SOURCE_SHA=' + self.RECORD['source_sha'],
            'BUILT_AT=' + self.RECORD['built_at'], 'DOCKER_HOST=tcp://docker:2376',
            'DOCKER_TLS_VERIFY=1', 'DOCKER_CERT_PATH=/work/test-docker-certs',
            'TESTCONTAINERS_HOST_OVERRIDE=docker'])
        for args in commands:
            if args[:3] != ('docker', 'context', 'create'):
                self.assertNotIn('/fixture/parent-certs', ' '.join(args))
            self.assertNotIn('synthetic-publisher-secret', ' '.join(args))
            self.assertNotIn(':2375', ' '.join(args))
        self.assertEqual(self.pipe.call_args.args[0], ['git', '-C', str(self.root), 'archive', 'a' * 40])
        self.assertNotIn('GITEA_RELEASE_TOKEN', self.pipe.call_args.kwargs['env'])
        self.assertTrue(self.archive_output.closed)
        self.assertFalse(self.scratch.exists())
        metadata = json.loads((self.output / 'build.json').read_text())
        self.assertEqual(len(metadata['packages']), 1)
        self.assertEqual(metadata['verification']['cross_compiled'], [])
        self.assert_cleanup_complete(include_buildx=True, include_runtime=True)

    def test_image_context_preserves_public_modes_under_private_umask(self):
        (self.root / 'THIRD_PARTY_NOTICES.md').chmod(0o644)
        previous = os.umask(0o077)
        try:
            self.build()
        finally:
            os.umask(previous)
        self.assertEqual(self.context_modes, {'deploy/docker-entrypoint.sh': 0o755,
                                              'THIRD_PARTY_NOTICES.md': 0o644})

    def test_entrypoint_mode_is_explicit_in_runtime_dockerfile(self):
        dockerfile = (Path(__file__).resolve().parents[1] / 'Dockerfile.goreleaser').read_text()
        self.assertIn('COPY --chmod=0755 deploy/docker-entrypoint.sh /app/docker-entrypoint.sh', dockerfile)
        self.assertNotIn('RUN chmod +x /app/docker-entrypoint.sh', dockerfile)

    def test_final_oci_image_entrypoint_runs_before_metadata_is_written(self):
        self.build()
        exported, = [args for kind, args in self.events if kind == 'run' and args[:2] == ('skopeo', 'copy')]
        self.assertEqual(exported[2:6], ('--override-os', 'linux', '--override-arch', 'amd64'))
        self.assertIn('oci-archive:' + str(self.output / 'image.oci'), exported)
        runtime, = [args for kind, args in self.events if kind == 'process' and args[:2] == ('docker', 'run')]
        self.assertEqual(runtime[runtime.index('--network') + 1], 'none')
        self.assertNotIn('--entrypoint', runtime)
        self.assertEqual(runtime[-2:], (self.PREFIX + '-runtime:latest', '-version'))
        self.assertNotIn('synthetic-publisher-secret', ' '.join(runtime))
        self.assertTrue((self.output / 'build.json').exists())
        self.assert_cleanup_complete(include_buildx=True, include_runtime=True)

    def test_final_image_export_load_start_or_identity_failure_blocks_metadata_and_cleans_up(self):
        for stage in ('runtime-export', 'runtime-load', 'runtime-start', 'runtime-wrong-version',
                      'runtime-wrong-commit', 'runtime-timeout'):
            with self.subTest(stage=stage):
                self.events.clear()
                self.failure = stage
                self.archive_output = io.BytesIO(b'fixed source archive')
                self.archive.stdout = self.archive_output
                with self.assertRaises((RuntimeError, subprocess.CalledProcessError, subprocess.TimeoutExpired)):
                    self.build()
                self.assertFalse((self.output / 'build.json').exists())
                self.assert_cleanup_complete(include_buildx=True, include_runtime=True)
                self.assertFalse(self.scratch.exists())

    def test_buildx_binds_named_tls_context_and_cleans_builder_before_context(self):
        self.build()
        context = self.PREFIX + '-context'
        builder = self.PREFIX + '-oci'
        self.assertIn(('run', ('docker', 'context', 'create', context, '--docker',
                                   'host=tcp://docker:2376,ca=/fixture/parent-certs/ca.pem,'
                                   'cert=/fixture/parent-certs/cert.pem,key=/fixture/parent-certs/key.pem')), self.events)
        self.assertIn(('run', ('docker', 'buildx', 'create', '--name', builder, '--driver', 'docker-container', context)), self.events)
        build, = [args for kind, args in self.events if kind == 'process' and args[:3] == ('docker', 'buildx', 'build')]
        self.assertEqual(build[build.index('--builder') + 1], builder)
        cleaned = [args for kind, args in self.events if kind == 'cleanup']
        self.assertLess(cleaned.index(('docker', 'buildx', 'rm', builder)),
                        cleaned.index(('docker', 'context', 'rm', context)))

    def assert_cleanup_complete(self, *, include_buildx=False, candidate=True, include_runtime=False):
        cleaned = [args for kind, args in self.events if kind == 'cleanup']
        expected = [('docker', 'rm', '-f', '-v', self.PREFIX + '-' + name) for name in ('docker', 'redis', 'postgres')]
        if candidate:
            expected.insert(0, ('docker', 'rm', '-f', '-v', self.PREFIX + '-build'))
        expected += [('docker', 'network', 'rm', self.PREFIX), ('docker', 'image', 'rm', self.PREFIX + '-candidate')]
        if include_buildx:
            expected = [('docker', 'buildx', 'rm', self.PREFIX + '-oci'),
                        ('docker', 'context', 'rm', self.PREFIX + '-context')] + expected
        if include_runtime:
            expected = [('docker', 'rm', '-f', '-v', self.PREFIX + '-runtime'),
                        ('docker', 'image', 'rm', self.PREFIX + '-runtime:latest')] + expected
        self.assertEqual(cleaned, expected)
        self.assertFalse(any('prune' in args for _, args in self.events))

    def test_source_copy_and_candidate_start_failure_clean_all_task_resources(self):
        for stage in ('source-copy', 'candidate-start', 'candidate-cert-copy', 'candidate-create'):
            with self.subTest(stage=stage):
                self.events.clear()
                self.archive_output = io.BytesIO(b'fixed source archive')
                self.archive.stdout = self.archive_output
                self.failure = stage
                with self.assertRaises(RuntimeError if stage == 'candidate-start' else subprocess.CalledProcessError):
                    self.build()
                self.assert_cleanup_complete()
                self.assertFalse(self.scratch.exists())
                if stage in ('source-copy', 'candidate-start'):
                    self.assertTrue(self.archive_output.closed)
                self.assertFalse(any(args[:3] == ('docker', 'context', 'create') for _, args in self.events))

    def test_candidate_failure_reports_complete_output_without_workflow_commands(self):
        self.failure = 'candidate-start'
        self.candidate_log = (b'panic: test timed out\nFAIL first_test\n' + b'x' * 24000
                              + b'\n::error::untrusted\n\x1b[2J\r\x00\xff\nlast diagnostic\n')
        console = io.StringIO()
        with redirect_stdout(console), self.assertRaisesRegex(RuntimeError, 'Isolated source checks or build failed'):
            self.build()
        chunks = console.getvalue().splitlines()
        self.assertTrue(all(line.startswith('Candidate log chunk: ') for line in chunks))
        decoded = [ast.literal_eval(line.removeprefix('Candidate log chunk: ')) for line in chunks]
        self.assertEqual(b''.join(decoded), self.candidate_log)
        self.assertTrue(all(0 < len(chunk) <= 8192 for chunk in decoded))
        self.assertFalse((self.output / 'build.json').exists())
        self.assert_cleanup_complete()
        self.assertFalse(self.scratch.exists())

    def test_daemon_start_and_certificate_copy_failure_cleanup_anonymous_volumes(self):
        for stage in ('daemon-create', 'daemon-cert-copy'):
            with self.subTest(stage=stage):
                self.events.clear()
                self.failure = stage
                with self.assertRaises(subprocess.CalledProcessError):
                    self.build()
                self.assert_cleanup_complete(candidate=False)
                if stage == 'daemon-cert-copy':
                    self.assertFalse(self.scratch.exists())
                self.assertFalse(any(args[:2] == ('docker', 'create') for _, args in self.events))

    def test_daemon_health_failure_cleans_up_without_copying_certificates(self):
        self.ready.side_effect = [None, None, RuntimeError('daemon not ready')]
        with self.assertRaisesRegex(RuntimeError, 'daemon not ready'):
            self.build()
        self.assert_cleanup_complete(candidate=False)
        self.assertFalse(any(args[:2] == ('docker', 'cp') for _, args in self.events))

    def test_context_builder_and_oci_build_failure_cleanup(self):
        for stage in ('context-create', 'builder-create', 'oci-build'):
            with self.subTest(stage=stage):
                self.events.clear()
                self.failure = stage
                self.archive_output = io.BytesIO(b'fixed source archive')
                self.archive.stdout = self.archive_output
                with self.assertRaises(subprocess.CalledProcessError):
                    self.build()
                if stage == 'context-create':
                    cleaned = [args for kind, args in self.events if kind == 'cleanup']
                    self.assertEqual(cleaned[0], ('docker', 'context', 'rm', self.PREFIX + '-context'))
                    self.assertFalse(any(args[:3] == ('docker', 'buildx', 'create') for _, args in self.events))
                else:
                    self.assert_cleanup_complete(include_buildx=True)
                self.assertFalse(self.scratch.exists())


class SinglePlatformArtifactTests(unittest.TestCase):
    def setUp(self):
        self.directory = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.archive = self.directory / 'image.oci'

    def fixture(self, platforms, *, direct=False):
        import hashlib
        contents = {'oci-layout': b'{"imageLayoutVersion":"1.0.0"}'}
        def blob(value, media):
            content = json.dumps(value).encode()
            digest = hashlib.sha256(content).hexdigest()
            contents['blobs/sha256/' + digest] = content
            return dict(mediaType=media, digest='sha256:' + digest, size=len(content))
        manifests = []
        for arch in platforms:
            config = blob(dict(os='linux', architecture=arch), 'application/vnd.oci.image.config.v1+json')
            descriptor = blob(dict(schemaVersion=2, config=config, layers=[]),
                              'application/vnd.oci.image.manifest.v1+json')
            descriptor['platform'] = dict(os='linux', architecture=arch)
            manifests.append(descriptor)
        top = manifests[0] if direct else blob(dict(schemaVersion=2, manifests=manifests),
                                               'application/vnd.oci.image.index.v1+json')
        top['annotations'] = {'org.opencontainers.image.ref.name': 'v2.29.2-custom.1'}
        contents['index.json'] = json.dumps(dict(schemaVersion=2, manifests=[top])).encode()
        with tarfile.open(self.archive, 'w') as archive:
            for name, content in contents.items():
                entry = tarfile.TarInfo(name)
                entry.size = len(content)
                archive.addfile(entry, io.BytesIO(content))

    def test_direct_buildx_manifest_becomes_single_child_index_preserving_version(self):
        self.fixture(['amd64'], direct=True)
        release_build.ensure_amd64_index(self.archive)
        image = release_build.oci_image(self.archive, 'v2.29.2-custom.1', 6)
        self.assertEqual(set(image['platforms']), {'linux/amd64'})
        with tarfile.open(self.archive) as archive:
            index = json.load(archive.extractfile('index.json'))
        self.assertEqual(index['manifests'][0]['annotations']['org.opencontainers.image.ref.name'], 'v2.29.2-custom.1')
        before = self.archive.read_bytes()
        release_build.ensure_amd64_index(self.archive)
        self.assertEqual(self.archive.read_bytes(), before)

    def test_schema6_rejects_dual_platform_and_legacy_schemas_require_both_platforms(self):
        self.fixture(['amd64', 'arm64'])
        with self.assertRaisesRegex(ValueError, 'platforms differ'):
            release_build.oci_image(self.archive, 'v2.29.2-custom.1', 6)
        for schema in (None, 4, 5):
            self.assertEqual(len(release_build.oci_image(self.archive, 'v2.29.2-custom.1', schema)['platforms']), 2)
        self.fixture(['amd64'])
        for schema in (None, 4, 5):
            with self.subTest(schema=schema), self.assertRaisesRegex(ValueError, 'platforms differ'):
                release_build.oci_image(self.archive, 'v2.29.2-custom.1', schema)

    def test_direct_arm64_cannot_be_relabelled_amd64(self):
        self.fixture(['arm64'], direct=True)
        with self.assertRaisesRegex(ValueError, 'Expected native linux/amd64'):
            release_build.ensure_amd64_index(self.archive)

    def test_measured_binary_fits_bounded_budget_but_upload_and_oversize_limits_stay_strict(self):
        entry = tarfile.TarInfo('sub2api-linux-amd64')
        for size, limit, accepted in ((182_673_568, release_build.BINARY_LIMIT, True),
                                     (256_000_000, release_build.BINARY_LIMIT, False),
                                     (182_673_568, release_build.LIMIT, False)):
            entry.size = size
            stream, process = MagicMock(), MagicMock()
            stream.next.side_effect = [entry, None]
            stream.extractfile.return_value = io.BytesIO(b'fixture')
            process.stdout = io.BytesIO()
            process.wait.return_value = 0
            process.__enter__.return_value = process
            output = self.directory / str(limit)
            with self.subTest(size=size, limit=limit), patch.object(release_build.subprocess, 'Popen', return_value=process), \
                 patch.object(release_build.tarfile, 'open') as opened:
                opened.return_value.__enter__.return_value = stream
                if accepted:
                    release_build.copy_artifact('candidate', entry.name, output, limit)
                    self.assertEqual(output.read_bytes(), b'fixture')
                    output.unlink()
                else:
                    with self.assertRaisesRegex(ValueError, 'oversized candidate artifact'):
                        release_build.copy_artifact('candidate', entry.name, output, limit)
                    self.assertFalse(output.exists())
        self.assertEqual(release_build.LIMIT, 90_000_000)
        self.assertEqual(release_build.PLATFORMS, ('linux/amd64',))
        self.assertEqual(release_build.names('v2.29.2-custom.1', 6), ['sub2api_v2.29.2-custom.1_linux_amd64.tar.gz'])
        for schema in (None, 4, 5):
            self.assertEqual(len(release_build.names('v2.29.2-custom.1', schema)), 6)


if __name__ == '__main__':
    unittest.main()
