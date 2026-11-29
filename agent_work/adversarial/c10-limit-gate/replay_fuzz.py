#!/usr/bin/env python3
"""Replay retained fuzz inputs without a random fuzz search or product edits."""
import io, os, pathlib, shutil, subprocess, tarfile, tempfile
here = pathlib.Path(__file__).resolve().parent
root = here.parents[2]
outputs = []
with tempfile.TemporaryDirectory(prefix='scratch-replay-', dir=here) as tmp:
    tmp = pathlib.Path(tmp)
    archive = subprocess.check_output(['git','archive','HEAD','go.mod','go.sum','internal'],cwd=root)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tf:
        tf.extractall(tmp, filter='data')
    env = dict(os.environ,PATH='/usr/local/go/bin:'+os.environ['PATH'])
    for target,plant in [('FuzzLimitOps','limit-account-after'),('FuzzRateGateOps','gate-heap-fix')]:
        cases = list((here/'corpus'/target).glob('*'))
        assert cases, f'No retained inputs for {target}'
        dest = tmp/'internal/admission/testdata/fuzz'/target
        dest.mkdir(parents=True,exist_ok=True)
        for case in cases:
            shutil.copy2(case,dest/case.name)
            for mutation in ['',plant]:
                run = subprocess.run(['go','test','-count=1','-run',f'^{target}/{case.name}$','./internal/admission'],cwd=tmp,env=dict(env,MG_FUZZ_PLANT=mutation),stdout=subprocess.PIPE,stderr=subprocess.STDOUT,timeout=60)
                text = run.stdout.decode()
                outputs.append(f'{target}/{case.name} plant={mutation or "none"}\n{text}')
                assert (run.returncode==0) == (not mutation), text
                if mutation:
                    assert '--- FAIL: '+target in text and 'op ' in text,text
(here/'corpus-replay.log').write_text('\n'.join(outputs))
print('Retained inputs pass without plants and fail with plants.')
