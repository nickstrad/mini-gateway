#!/usr/bin/env python3
"""Remove only the new invariant call in a disposable, scoped checkout."""
import io, os, pathlib, shutil, subprocess, tarfile, tempfile
here = pathlib.Path(__file__).resolve().parent
root = here.parents[2]
with tempfile.TemporaryDirectory(prefix='scratch-mutation-', dir=here) as tmp:
    tmp = pathlib.Path(tmp)
    archive = subprocess.check_output(['git', 'archive', 'HEAD', 'go.mod', 'go.sum', 'internal', 'test/e2e'], cwd=root)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tf:
        tf.extractall(tmp, filter='data')
    dest = tmp / 'agent_work/adversarial/c10-limit-gate'
    dest.mkdir(parents=True)
    for source in here.glob('*_test.go'):
        shutil.copy2(source, dest / source.name)
    p = tmp / 'internal/proxy/engine.go'
    source = p.read_text()
    needle = '\tif err := e.limitAndGateCheck(); err != nil {\n\t\treturn err\n\t}\n'
    assert source.count(needle) == 1
    p.write_text(source.replace(needle, ''))
    env = dict(os.environ, PATH='/usr/local/go/bin:' + os.environ['PATH'])
    run = subprocess.run(['go', 'test', '-count=1', '-run', '^TestAdv_18_', './agent_work/adversarial/c10-limit-gate'], cwd=tmp, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=90)
    (here / 'mutation.log').write_bytes(run.stdout)
    output = run.stdout.decode()
    assert run.returncode != 0 and 'engine accepted' in output, output
    print('Invariant-call removal killed by adversarial checks; see mutation.log')
