"""Create and remove the run-scoped TLS Docker engine on the Runner's parent daemon."""

from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import time

from delivery_ci import identity
from release_build import TEST_DOCKER_IMAGE

LABEL = 'io.eezd.sub2api.release'
HEX_ID = re.compile(r'(?:[0-9a-f]{12}|[0-9a-f]{64})')
VOLUME_LABEL = LABEL + '.volume'


def root_path():
    return Path(os.environ['RUNNER_TEMP']).resolve() / ('sub2api-build-engine-' + identity())


def alias():
    return 'sub2api-build-' + identity()


def parent_env(home):
    # Bootstrap and cleanup never inherit the release token, Docker context, helper, or authfile.
    return {
        'PATH': '/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin',
        'HOME': str(home),
        'DOCKER_CONFIG': str(home / 'docker'),
        'DOCKER_HOST': 'unix:///var/run/docker.sock',
        'DOCKER_CONTEXT': '',
        'DOCKER_TLS': '',
        'DOCKER_TLS_VERIFY': '',
        'DOCKER_CERT_PATH': '',
        'REGISTRY_AUTH_FILE': '',
        'GIT_CONFIG_NOSYSTEM': '1',
        'LANG': 'C.UTF-8',
    }


def docker(*args, env=None, timeout=60):
    return subprocess.run(['docker', *args], check=True, text=True, capture_output=True,
                          env=env or parent_env(root_path() / 'home'), timeout=timeout).stdout.strip()


def read_json(*args, env=None):
    return json.loads(docker(*args, env=env))


def inspect_container(name, env):
    result = subprocess.run(['docker', 'inspect', name], check=False, text=True, capture_output=True,
                            env=env, timeout=60)
    if result.returncode:
        if 'no such object' in result.stderr.lower():
            return None
        raise subprocess.CalledProcessError(result.returncode, result.args, result.stdout, result.stderr)
    rows = json.loads(result.stdout)
    if len(rows) != 1:
        raise ValueError('Docker container inspection was not unique')
    return rows[0]


def identify_job(env):
    selector = os.environ.get('HOSTNAME', '')
    if not HEX_ID.fullmatch(selector):
        raise ValueError('HOSTNAME is not a Docker container ID selector')
    current_pid_ns = os.readlink('/proc/self/ns/pid')
    current_net_ns = os.readlink('/proc/self/ns/net')
    rows = read_json('inspect', selector, env=env)
    if not isinstance(rows, list) or len(rows) != 1:
        raise ValueError('Runner job container selector is not unique')
    row = rows[0]
    container_id = row.get('Id', '')
    if not re.fullmatch(r'[0-9a-f]{64}', container_id) or not container_id.startswith(selector):
        raise ValueError('Runner job container ID does not match selector')
    state = row.get('State') or {}
    host_config = row.get('HostConfig') or {}
    if state.get('Running') is not True or host_config.get('PidMode') == 'host' or host_config.get('NetworkMode') == 'host':
        raise ValueError('Runner job container is not isolated and running')
    for namespace in ('pid', 'net'):
        found = docker('exec', container_id, 'readlink', f'/proc/self/ns/{namespace}', env=env)
        expected = current_pid_ns if namespace == 'pid' else current_net_ns
        if found != expected:
            raise ValueError(f'Runner job {namespace} namespace identity mismatch')
    networks = (row.get('NetworkSettings') or {}).get('Networks') or {}
    eligible = []
    for name, details in networks.items():
        if name not in ('host', 'none') and details.get('NetworkID'):
            network = read_json('network', 'inspect', details['NetworkID'], env=env)
            if (isinstance(network, list) and len(network) == 1 and network[0].get('Id') == details['NetworkID'] and
                    network[0].get('Driver') == 'bridge' and network[0].get('Scope') == 'local' and
                    network[0].get('Name') != 'bridge'):
                eligible.append(network[0]['Id'])
    eligible = sorted(set(eligible))
    if len(eligible) != 1:
        raise ValueError('Runner job must have exactly one available local bridge network')
    return container_id, eligible[0]


def bootstrap():
    root = root_path()
    root.parent.mkdir(parents=True, exist_ok=True)
    root.mkdir(mode=0o700)
    home = root / 'home'
    home.mkdir(mode=0o700)
    config = root / 'docker'
    config.mkdir(mode=0o700)
    env = parent_env(home)
    name = 'sub2api-release-engine-' + identity()
    owner_path = root / 'owner.json'
    owner_path.write_text(json.dumps({'name': name, 'run': identity()}))
    owner_path.chmod(0o600)
    try:
        if os.name != 'posix' or not Path('/var/run/docker.sock').exists() or not stat_is_socket('/var/run/docker.sock'):
            raise ValueError('Runner parent Docker socket is unavailable')
        info = read_json('info', '--format', '{{json .}}', env=env)
        if (info.get('OSType'), info.get('Architecture')) not in (('linux', 'x86_64'), ('linux', 'amd64')):
            raise ValueError('Runner parent daemon must be native Linux amd64')
        _container_id, network_id = identify_job(env)
        service = alias()
        labels = ['--label', LABEL + '=true', '--label', LABEL + '.run=' + identity()]
        volumes = []
        for purpose in ('certs', 'data'):
            volume = docker('volume', 'create', '--label', VOLUME_LABEL + '=' + identity(),
                            '--label', VOLUME_LABEL + '.purpose=' + purpose, env=env)
            volumes.append(volume)
        docker('run', '-d', '--name', name, *labels, '--network', network_id,
               '--network-alias', service, '--hostname', service, '--privileged',
               '--memory=12g', '--memory-swap=12g', '--cpus=4', '--cgroupns=private',
               '--env', 'DOCKER_TLS_CERTDIR=/certs',
               '--mount', f'type=volume,source={volumes[0]},destination=/certs',
               '--mount', f'type=volume,source={volumes[1]},destination=/var/lib/docker',
               TEST_DOCKER_IMAGE, env=env)
        # Check the kernel limits before allowing any nested builds on this shared host.
        limits = docker('exec', name, 'cat', '/sys/fs/cgroup/memory.max', '/sys/fs/cgroup/memory.swap.max', env=env)
        if limits.splitlines() != [str(12 * 1024**3), '0']:
            raise RuntimeError('Run-scoped Docker memory or swap limit is not enforced')
        certs = root / 'certs'
        certs.mkdir(mode=0o700)
        for _ in range(60):
            try:
                docker('exec', name, 'sh', '-c',
                       'test -s /certs/client/ca.pem && test -s /certs/client/cert.pem && '
                       'test -s /certs/client/key.pem && docker --host unix:///var/run/docker.sock info >/dev/null', env=env)
                break
            except subprocess.CalledProcessError:
                time.sleep(1)
        else:
            raise RuntimeError('Run-scoped TLS Docker engine certificates or daemon are not ready')
        for filename in ('ca.pem', 'cert.pem', 'key.pem'):
            docker('cp', f'{name}:/certs/client/{filename}', str(certs / filename), env=env)
            (certs / filename).chmod(0o600)
        for _ in range(60):
            try:
                info = docker('--host', f'tcp://{service}:2376', '--tlsverify',
                              '--tlscacert', str(certs / 'ca.pem'), '--tlscert', str(certs / 'cert.pem'),
                              '--tlskey', str(certs / 'key.pem'), 'info', '--format', '{{.OSType}}/{{.Architecture}}',
                              env=env)
                if info not in ('linux/x86_64', 'linux/amd64'):
                    raise ValueError('Run-scoped Docker engine must be native Linux amd64')
                break
            except subprocess.CalledProcessError:
                time.sleep(1)
        else:
            raise RuntimeError('Run-scoped TLS Docker engine did not become reachable')
        output = os.environ.get('GITHUB_OUTPUT')
        if not output:
            raise ValueError('GITHUB_OUTPUT is required to pass the run-scoped TLS endpoint')
        with open(output, 'a', encoding='utf-8') as stream:
            stream.write(f'docker_host=tcp://{service}:2376\n')
            stream.write('docker_tls_verify=1\n')
            stream.write(f'docker_cert_path={certs}\n')
    except BaseException:
        try:
            cleanup_parent(env=env)
        except Exception as error:
            print('Build-engine cleanup also failed: ' + str(error), file=sys.stderr, flush=True)
        raise


def stat_is_socket(path):
    try:
        return stat.S_ISSOCK(os.stat(path).st_mode)
    except OSError:
        return False


def cleanup_parent(*, env=None):
    root = root_path()
    env = env or parent_env(root / 'home')
    if root.is_symlink():
        raise ValueError('Refusing symlink build-engine cleanup')
    owner_path = root / 'owner.json'
    if root.exists() and owner_path.exists():
        owner = json.loads(owner_path.read_text())
        if owner.get('name') != 'sub2api-release-engine-' + identity() or owner.get('run') != identity():
            raise ValueError('Build-engine cleanup ownership mismatch')
        row = inspect_container(owner['name'], env)
        if row is not None:
            labels = (row.get('Config') or {}).get('Labels') or {}
            if labels.get(LABEL) != 'true' or labels.get(LABEL + '.run') != identity() or (row.get('Config') or {}).get('Image') != TEST_DOCKER_IMAGE:
                raise ValueError('Refusing to remove an unowned build engine')
            docker('rm', '-f', '-v', owner['name'], env=env)
        names = docker('volume', 'ls', '--quiet', '--filter', 'label=' + VOLUME_LABEL + '=' + identity(), env=env).splitlines()
        for name in names:
            details = read_json('volume', 'inspect', name, env=env)
            labels = details[0].get('Labels') or {}
            if labels.get(VOLUME_LABEL) != identity() or labels.get(VOLUME_LABEL + '.purpose') not in ('certs', 'data'):
                raise ValueError('Refusing to remove an unowned build-engine volume')
            docker('volume', 'rm', name, env=env)
        shutil.rmtree(root)
    elif root.exists():
        raise ValueError('Build-engine state has no ownership record')


@contextmanager
def build_configuration():
    # Credentials and anonymous checks change HOME/DOCKER_CONFIG; Buildx state must survive both.
    old = {key: os.environ.get(key) for key in ('DOCKER_CONFIG', 'BUILDX_CONFIG')}
    config = root_path() / 'docker'
    if not config.is_dir():
        raise ValueError('Run-scoped build-engine configuration is unavailable')
    os.environ.update(DOCKER_CONFIG=str(config), BUILDX_CONFIG=str(config / 'buildx'))
    try:
        yield
    finally:
        for key, value in old.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def main():
    import sys
    if sys.argv[1:] == ['--cleanup']:
        cleanup_parent()
    elif not sys.argv[1:]:
        bootstrap()
    else:
        raise SystemExit('Usage: release_engine.py [--cleanup]')


if __name__ == '__main__':
    main()
