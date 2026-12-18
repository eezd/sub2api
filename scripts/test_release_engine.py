"""Offline tests of run-scoped TLS bootstrap, identity proof and precise cleanup."""
import copy
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import release_engine as engine


class ReleaseEngineTests(unittest.TestCase):
    ID = 'a' * 64
    NETWORK = 'b' * 64

    def setUp(self):
        self.temp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.enterContext(patch.dict(os.environ, {
            'RUNNER_TEMP': str(self.temp), 'CI_RUN_ID': '123', 'CI_RUN_ATTEMPT': '2',
            'HOSTNAME': self.ID[:12], 'GITHUB_OUTPUT': str(self.temp / 'output'),
            'GITEA_RELEASE_TOKEN': 'synthetic-secret', 'DOCKER_CONTEXT': 'foreign',
            'DOCKER_CONFIG': '/foreign-auth', 'HOME': '/foreign-home',
            'BUILDX_CONFIG': '/foreign-buildx', 'CI_GIT_HELPER': 'foreign-helper',
        }, clear=True))
        self.job = {'Id': self.ID, 'State': {'Running': True}, 'HostConfig': {},
                    'NetworkSettings': {'Networks': {'job-network': {'NetworkID': self.NETWORK}}}}
        self.network = {'Id': self.NETWORK, 'Name': 'job-network', 'Driver': 'bridge', 'Scope': 'local'}
        self.container = None
        self.volumes = {}
        self.calls = []
        self.fail_at = None
        self.failed = False
        self.ready_failures = 0
        self.limits = '12884901888\n0\n'
        self.enterContext(patch.object(engine.os, 'readlink', side_effect=lambda path: 'pid:[1]' if path.endswith('/pid') else 'net:[2]'))
        self.enterContext(patch.object(engine, 'stat_is_socket', return_value=True))
        self.enterContext(patch.object(engine.Path, 'exists', autospec=True, side_effect=self.exists))
        self.enterContext(patch.object(engine.subprocess, 'run', side_effect=self.process))
        self.sleep = self.enterContext(patch.object(engine.time, 'sleep'))

    @staticmethod
    def exists(path):
        return str(path) == '/var/run/docker.sock' or os.path.exists(path)

    def process(self, args, **kwargs):
        self.calls.append((args, kwargs))
        env = kwargs['env']
        self.assertEqual(env['DOCKER_HOST'], 'unix:///var/run/docker.sock')
        self.assertEqual(env['DOCKER_CONTEXT'], '')
        self.assertNotIn('GITEA_RELEASE_TOKEN', env)
        self.assertNotIn('CI_GIT_HELPER', env)
        self.assertNotIn('BUILDX_CONFIG', env)
        self.assertTrue(env['DOCKER_CONFIG'].startswith(str(engine.root_path())))
        self.assertEqual(env['HOME'], str(engine.root_path() / 'home'))
        command = args[1:]
        if self.fail_at and not self.failed and command[:len(self.fail_at)] == self.fail_at:
            self.failed = True
            raise subprocess.CalledProcessError(1, args, stderr='injected failure')
        result = ''
        if command[0] == 'info':
            result = json.dumps({'OSType': 'linux', 'Architecture': 'x86_64'})
        elif command[0] == 'inspect':
            if command[1] in (self.ID[:12], self.ID):
                result = json.dumps([self.job])
            elif self.container is not None:
                result = json.dumps([self.container])
            else:
                return subprocess.CompletedProcess(args, 1, '', 'Error: No such object: engine')
        elif command[:2] == ['network', 'inspect']:
            result = json.dumps([self.network])
        elif command[0] == 'exec' and command[1] == self.ID:
            result = 'pid:[1]' if command[-1].endswith('/pid') else 'net:[2]'
        elif command[:2] == ['volume', 'create']:
            name = 'volume-' + str(len(self.volumes))
            labels = dict(command[i + 1].split('=', 1) for i, value in enumerate(command) if value == '--label')
            self.volumes[name] = labels
            result = name
        elif command[0] == 'run':
            labels = dict(command[i + 1].split('=', 1) for i, value in enumerate(command) if value == '--label')
            self.container = {'Config': {'Image': engine.TEST_DOCKER_IMAGE, 'Labels': labels}}
        elif command[0] == 'exec' and command[2:] == ['cat', '/sys/fs/cgroup/memory.max', '/sys/fs/cgroup/memory.swap.max']:
            result = self.limits
        elif command[0] == 'exec':
            self.assertIn('test -s /certs/client/ca.pem', command[-1])
            self.assertIn('test -s /certs/client/cert.pem', command[-1])
            self.assertIn('test -s /certs/client/key.pem', command[-1])
            self.assertIn('docker --host unix:///var/run/docker.sock info', command[-1])
            if self.ready_failures:
                self.ready_failures -= 1
                raise subprocess.CalledProcessError(1, args)
        elif command[0] == 'cp':
            Path(command[-1]).write_text('synthetic certificate')
        elif command[0] == '--host':
            self.assertEqual(command[1], 'tcp://sub2api-build-123-2:2376')
            self.assertIn('--tlsverify', command)
            result = 'linux/x86_64'
        elif command[0] == 'rm':
            self.container = None
        elif command[:2] == ['volume', 'ls']:
            self.assertIn('label=' + engine.VOLUME_LABEL + '=123-2', command)
            result = '\n'.join(self.volumes)
        elif command[:2] == ['volume', 'inspect']:
            result = json.dumps([{'Labels': self.volumes[command[-1]]}])
        elif command[:2] == ['volume', 'rm']:
            del self.volumes[command[-1]]
        else:
            self.fail('Unexpected Docker command: ' + repr(command))
        return subprocess.CompletedProcess(args, 0, result, '')

    def test_bootstrap_preserves_identity_failure_when_parent_cleanup_fails(self):
        import io
        stderr = io.StringIO()
        with (patch.object(engine, 'identify_job', side_effect=ValueError('job identity mismatch')),
              patch.object(engine, 'cleanup_parent', side_effect=RuntimeError('parent transport unavailable')),
              patch.object(engine.sys, 'stderr', stderr)):
            with self.assertRaisesRegex(ValueError, 'job identity mismatch'):
                engine.bootstrap()
        self.assertIn('Build-engine cleanup also failed: parent transport unavailable', stderr.getvalue())

    def test_bootstrap_private_paths_tls_outputs_and_precise_cleanup(self):
        engine.bootstrap()
        root = engine.root_path()
        for path in (root, root / 'home', root / 'docker', root / 'certs'):
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o700)
        for path in (root / 'owner.json', *list((root / 'certs').iterdir())):
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
        self.assertEqual((self.temp / 'output').read_text(),
                         f'docker_host=tcp://sub2api-build-123-2:2376\ndocker_tls_verify=1\ndocker_cert_path={root / "certs"}\n')
        command = next(args for args, _ in self.calls if args[1] == 'run')
        self.assertIn(self.NETWORK, command)
        for limit in ('--memory=12g', '--memory-swap=12g', '--cpus=4', '--cgroupns=private'):
            self.assertIn(limit, command)
        self.assertEqual(command[-1], engine.TEST_DOCKER_IMAGE)
        self.assertNotIn('-p', command)
        self.assertFalse(any('/var/run/docker.sock:' in value for value in command))
        engine.cleanup_parent()
        self.assertIsNone(self.container)
        self.assertEqual(self.volumes, {})
        self.assertFalse(root.exists())
        count = len(self.calls)
        engine.cleanup_parent()
        self.assertEqual(count, len(self.calls))
        self.assertFalse(any('prune' in args for args, _ in self.calls))

    def test_missing_kernel_limits_abort_and_cleanup_before_exposing_engine(self):
        for limits in ('max\n0', '12884901888\nmax', '12884901888\n1048576'):
            with self.subTest(limits=limits):
                self.limits = limits
                with self.assertRaisesRegex(RuntimeError, 'limit is not enforced'):
                    engine.bootstrap()
                self.assertIsNone(self.container)
                self.assertEqual(self.volumes, {})
                self.assertFalse((self.temp / 'output').exists())
                self.assertFalse(any(args[1] == 'cp' for args, _ in self.calls))

    def test_certificates_copied_only_after_three_files_and_daemon_ready(self):
        self.ready_failures = 2
        engine.bootstrap()
        self.assertEqual(self.sleep.call_count, 2)
        copied = [i for i, (args, _) in enumerate(self.calls) if args[1] == 'cp']
        ready = [i for i, (args, _) in enumerate(self.calls) if args[1] == 'exec' and args[2] != self.ID]
        self.assertEqual(len(copied), 3)
        self.assertGreater(min(copied), max(ready))

    def test_readiness_failure_is_bounded_and_removes_parent_resources(self):
        self.ready_failures = 60
        with self.assertRaisesRegex(RuntimeError, 'certificates or daemon'):
            engine.bootstrap()
        self.assertEqual(self.sleep.call_count, 60)
        self.assertFalse(any(args[1] == 'cp' for args, _ in self.calls))
        self.assertIsNone(self.container)
        self.assertEqual(self.volumes, {})
        self.assertFalse(engine.root_path().exists())

    def test_partial_mutation_failures_are_not_retried_and_are_cleaned(self):
        for stage in (['volume', 'create'], ['run'], ['cp']):
            with self.subTest(stage=stage):
                self.calls.clear()
                self.fail_at, self.failed = stage, False
                with self.assertRaises(subprocess.CalledProcessError):
                    engine.bootstrap()
                matched = [args for args, _ in self.calls if args[1:1 + len(stage)] == stage]
                self.assertEqual(len(matched), 1)
                self.assertIsNone(self.container)
                self.assertEqual(self.volumes, {})
                self.assertFalse(engine.root_path().exists())

    def test_lost_write_response_is_not_retried_and_label_discovery_cleans_it(self):
        original = self.process
        for stage in (['volume', 'create'], ['run']):
            with self.subTest(stage=stage):
                self.calls.clear()
                failed = False
                def lose_response(args, **kwargs):
                    nonlocal failed
                    result = original(args, **kwargs)
                    if not failed and args[1:1 + len(stage)] == stage:
                        failed = True
                        raise subprocess.CalledProcessError(1, args, stderr='response lost')
                    return result
                with patch.object(engine.subprocess, 'run', side_effect=lose_response):
                    with self.assertRaises(subprocess.CalledProcessError):
                        engine.bootstrap()
                self.assertEqual(len([args for args, _ in self.calls if args[1:1 + len(stage)] == stage]), 1)
                self.assertIsNone(self.container)
                self.assertEqual(self.volumes, {})
                self.assertFalse(engine.root_path().exists())

    def test_cancel_fallback_finds_volumes_even_without_container(self):
        engine.bootstrap()
        self.container = None
        engine.cleanup_parent()
        self.assertEqual(self.volumes, {})
        self.assertFalse(engine.root_path().exists())

    def test_namespace_mismatch_refuses_all_mutations(self):
        with patch.object(engine.os, 'readlink', return_value='foreign:[3]'):
            with self.assertRaisesRegex(ValueError, 'namespace identity mismatch'):
                engine.bootstrap()
        self.assertFalse(any(args[1] in ('run', 'volume') and args[2] != 'ls' for args, _ in self.calls))
        self.assertFalse(engine.root_path().exists())

    def test_hostname_is_only_selector_not_identity_proof(self):
        for hostname in ('runner-name', 'short', 'A' * 12, self.ID[:12]):
            with self.subTest(hostname=hostname), patch.dict(os.environ, HOSTNAME=hostname):
                self.job['Id'] = 'c' * 64
                with self.assertRaises(ValueError):
                    engine.identify_job(engine.parent_env(engine.root_path() / 'home'))
        self.assertFalse(any(args[1] == 'exec' for args, _ in self.calls))

    def test_non_running_or_host_namespaces_are_rejected(self):
        for changes in ({'State': {'Running': False}}, {'HostConfig': {'PidMode': 'host'}},
                        {'HostConfig': {'NetworkMode': 'host'}}):
            with self.subTest(changes=changes):
                old = copy.deepcopy(self.job)
                self.job.update(changes)
                with self.assertRaisesRegex(ValueError, 'not isolated and running'):
                    engine.identify_job(engine.parent_env(engine.root_path() / 'home'))
                self.job = old
        self.assertFalse(any(args[1] == 'exec' for args, _ in self.calls))

    def test_ambiguous_or_default_bridge_network_refuses_bootstrap(self):
        for network, networks in ((dict(self.network, Name='bridge'), self.job['NetworkSettings']['Networks']),
                                  (dict(self.network, Driver='host'), self.job['NetworkSettings']['Networks']),
                                  (self.network, {})):
            with self.subTest(network=network, networks=networks):
                self.network = network
                self.job['NetworkSettings']['Networks'] = networks
                with self.assertRaisesRegex(ValueError, 'exactly one'):
                    engine.identify_job(engine.parent_env(engine.root_path() / 'home'))

    def test_multiple_reachable_bridges_are_ambiguous(self):
        self.job['NetworkSettings']['Networks']['other-network'] = {'NetworkID': 'c'*64}
        original = self.process
        def inspect_network(args, **kwargs):
            if args[1:3] == ['network', 'inspect']:
                return subprocess.CompletedProcess(args, 0, json.dumps([dict(self.network, Id=args[-1])]), '')
            return original(args, **kwargs)
        with patch.object(engine.subprocess, 'run', side_effect=inspect_network):
            with self.assertRaisesRegex(ValueError, 'exactly one'):
                engine.identify_job(engine.parent_env(engine.root_path() / 'home'))

    def test_cleanup_refuses_foreign_labels_or_image_and_preserves_state(self):
        engine.bootstrap()
        original = copy.deepcopy(self.container)
        for change in ({'Image': 'foreign'}, {'Labels': {engine.LABEL: 'true', engine.LABEL + '.run': '123-3'}}):
            with self.subTest(change=change):
                self.container = copy.deepcopy(original)
                self.container['Config'].update(change)
                count = len([args for args, _ in self.calls if args[1] == 'rm'])
                with self.assertRaisesRegex(ValueError, 'unowned build engine'):
                    engine.cleanup_parent()
                self.assertTrue(engine.root_path().exists())
                self.assertEqual(len([args for args, _ in self.calls if args[1] == 'rm']), count)

    def test_cleanup_refuses_foreign_volume_labels(self):
        engine.bootstrap()
        self.volumes['volume-0'][engine.VOLUME_LABEL] = 'other-run'
        with self.assertRaisesRegex(ValueError, 'unowned build-engine volume'):
            engine.cleanup_parent()
        self.assertTrue(engine.root_path().exists())
        self.assertIn('volume-0', self.volumes)

    def test_cleanup_refuses_symlink_and_owner_mismatch(self):
        root = engine.root_path()
        root.symlink_to(self.temp / 'elsewhere')
        with self.assertRaisesRegex(ValueError, 'symlink'):
            engine.cleanup_parent()
        root.unlink()
        engine.bootstrap()
        (root / 'owner.json').write_text(json.dumps({'name': 'foreign', 'run': '123-3'}))
        with self.assertRaisesRegex(ValueError, 'ownership mismatch'):
            engine.cleanup_parent()
        self.assertIsNotNone(self.container)

    def test_inspect_transport_failure_is_not_treated_as_absent_container(self):
        engine.bootstrap()
        self.fail_at = ['inspect', 'sub2api-release-engine-123-2']
        with self.assertRaises(subprocess.CalledProcessError):
            engine.cleanup_parent()
        self.assertTrue(engine.root_path().exists())
        self.assertIsNotNone(self.container)

    def test_buildx_configuration_survives_home_change_and_restores_environment(self):
        engine.bootstrap()
        previous = dict(os.environ)
        with engine.build_configuration():
            self.assertEqual(os.environ['DOCKER_CONFIG'], str(engine.root_path() / 'docker'))
            self.assertEqual(os.environ['BUILDX_CONFIG'], str(engine.root_path() / 'docker/buildx'))
            self.assertEqual(os.environ['HOME'], '/foreign-home')
        self.assertEqual(dict(os.environ), previous)


if __name__ == '__main__':
    unittest.main()
