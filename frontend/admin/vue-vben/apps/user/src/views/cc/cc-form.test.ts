import { describe, expect, it } from 'vitest';

import {
  CC_FIELDS,
  CC_FILTER_TYPES,
  changeField,
  changeOp,
  defaultParams,
  emptyCondition,
  emptyRule,
  filterProblem,
  groupProblem,
  matcherProblem,
  moveRule,
  opsFor,
  paramInputs,
  paramsForType,
  textToValues,
  valuesToText,
} from './cc-form';

describe('m7-01 CC form helpers', () => {
  it('r-CC-01 keeps operators within each field: counts use gt, IPs use CIDR operators', () => {
    expect(opsFor('status_404_count')).toEqual(['gt', 'eq', 'ne']);
    expect(opsFor('ip')).toContain('in_cidr');
    expect(opsFor('ip')).not.toContain('regex');
    expect(opsFor('country')).toEqual(['eq', 'ne']);
    expect(opsFor('nope')).toEqual([]);
    expect(CC_FIELDS).toHaveLength(19);
  });

  it('one value per line, blanks dropped', () => {
    expect(textToValues(' a \n\n b\r\n')).toEqual(['a', 'b']);
    expect(valuesToText(['a', 'b'])).toBe('a\nb');
  });

  it('changing the field keeps a still-valid operator and clears the header name', () => {
    const header = {
      field: 'header',
      key: 'X-Token',
      op: 'exists',
      values: [],
    };
    expect(changeField(header, 'ua')).toEqual({
      field: 'ua',
      key: '',
      op: 'exists',
      values: [],
    });
    const fixed = changeField(
      { field: 'uri', key: '', op: 'prefix', values: ['/a'] },
      'country',
    );
    expect(fixed.op).toBe('eq');
    expect(fixed.values).toEqual(['/a']);
    expect(changeField(emptyCondition(), 'ip').op).toBe('eq');
  });

  it('exists operators carry no values', () => {
    const c = changeOp(
      { field: 'header', key: 'x', op: 'eq', values: ['a'] },
      'not_exists',
    );
    expect(c.values).toEqual([]);
  });

  it('§9.12 each of the eleven filter types shows only its own parameters', () => {
    expect(CC_FILTER_TYPES).toHaveLength(11);
    expect(paramInputs('RATE')).toEqual([
      'windowSeconds',
      'totalThreshold',
      'urlThreshold',
    ]);
    expect(paramInputs('SLIDE')).toEqual(['windowSeconds', 'allowedFailures']);
    expect(paramInputs('URL_AUTH')).toContain('maxSkewSeconds');
    const stray = { ...defaultParams('RATE'), allowedFailures: 9 };
    expect(paramsForType('RATE', stray).allowedFailures).toBe(0);
    expect(paramsForType('RATE', stray).totalThreshold).toBe(200);
    const b = { ...defaultParams('URL_AUTH'), mode: 'B' };
    expect(paramsForType('URL_AUTH', b).timeParam).toBe('');
    expect(paramsForType('URL_AUTH', defaultParams('URL_AUTH')).timeParam).toBe(
      't',
    );
  });

  it('r-CC-01 reorders rules without losing any', () => {
    expect(moveRule(['a', 'b', 'c'], 1, -1)).toEqual(['b', 'a', 'c']);
    expect(moveRule(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'c', 'b']);
    expect(moveRule(['a', 'b'], 0, -1)).toEqual(['a', 'b']);
    expect(moveRule(['a', 'b'], 1, 1)).toEqual(['a', 'b']);
  });

  it('flags what the form can see before sending', () => {
    const group = {
      builtinCode: undefined,
      enabled: true,
      id: '',
      name: 'g',
      remark: '',
      revision: '',
      rules: [],
      sort: 0,
      system: false,
      usedBySites: '0',
      visible: true,
    };
    expect(groupProblem({ ...group, name: ' ' }, 100)).toBe('name');
    expect(groupProblem(group, 100)).toBe('noRules');
    const full = { ...emptyRule(), filter1Id: '2', matcherId: '1' };
    expect(groupProblem({ ...group, rules: [full] }, 100)).toBe('');
    expect(groupProblem({ ...group, rules: [full, full] }, 1)).toBe(
      'tooManyRules',
    );
    expect(
      groupProblem({ ...group, rules: [{ ...full, filter2Id: '2' }] }, 100),
    ).toBe('sameFilter');
    expect(
      groupProblem({ ...group, rules: [{ ...full, matcherId: '' }] }, 100),
    ).toBe('incompleteRule');
    const matcher = {
      conditions: [],
      enabled: true,
      id: '',
      name: 'm',
      remark: '',
      requiredCapabilities: [],
      system: false,
      usedByRules: '0',
    };
    expect(matcherProblem(matcher)).toBe('noConditions');
    expect(
      matcherProblem({
        ...matcher,
        conditions: [{ field: 'header', key: ' ', op: 'exists', values: [] }],
      }),
    ).toBe('headerName');
    expect(
      matcherProblem({
        ...matcher,
        conditions: [{ field: 'ua', key: '', op: 'eq', values: [] }],
      }),
    ).toBe('noValues');
    expect(
      matcherProblem({
        ...matcher,
        conditions: [{ field: 'ua', key: '', op: 'eq', values: ['a'] }],
      }),
    ).toBe('');
  });
});

describe('m7-03 URL authentication secret', () => {
  const base = {
    enabled: true,
    hasSecret: false,
    id: '',
    name: 'signed',
    params: defaultParams('URL_AUTH'),
    remark: '',
    secret: '',
    system: false,
    type: 'URL_AUTH',
    usedByRules: '0',
  };

  it('§9.12 a new URL_AUTH filter needs a secret of 8 to 128 visible characters', () => {
    expect(filterProblem(base)).toBe('secretRequired');
    expect(filterProblem({ ...base, secret: 'short' })).toBe('secretInvalid');
    expect(filterProblem({ ...base, secret: 'has a space' })).toBe(
      'secretInvalid',
    );
    expect(filterProblem({ ...base, secret: '密钥密钥密钥密钥密钥' })).toBe(
      'secretInvalid',
    );
    expect(filterProblem({ ...base, secret: 'x'.repeat(129) })).toBe(
      'secretInvalid',
    );
    expect(filterProblem({ ...base, secret: 'test-only-secret' })).toBe('');
  });

  it('an edit may leave the secret empty only when one is stored', () => {
    expect(filterProblem({ ...base, hasSecret: true, id: '3' })).toBe('');
    expect(
      filterProblem({ ...base, hasSecret: true, id: '3', secret: 'bad' }),
    ).toBe('secretInvalid');
  });

  it('other types need no secret, and still need a name', () => {
    expect(
      filterProblem({ ...base, params: defaultParams('JS'), type: 'JS' }),
    ).toBe('');
    expect(filterProblem({ ...base, name: ' ' })).toBe('name');
  });
});
