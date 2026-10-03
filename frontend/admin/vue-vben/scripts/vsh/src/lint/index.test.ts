import type { CAC } from 'cac';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { defineLintCommand } from './index';

const { execaCommand } = vi.hoisted(() => ({ execaCommand: vi.fn() }));

vi.mock('@vben/node-utils', () => ({ execaCommand }));

function createLintAction() {
  const action = vi.fn();
  const command = {
    action,
    option: vi.fn().mockReturnThis(),
    usage: vi.fn().mockReturnThis(),
  };
  defineLintCommand({ command: () => command } as unknown as CAC);
  const registeredAction = action.mock.calls[0]?.[0];
  if (!registeredAction) throw new Error('The lint command action was not registered');
  return registeredAction as (options: {
    format?: boolean;
  }) => Promise<void>;
}

describe('lint command orchestration (M0-02)', () => {
  beforeEach(() => {
    execaCommand.mockReset().mockResolvedValue(undefined);
  });

  it('runs every formatter in order and preserves all failures', async () => {
    const styleError = new Error('stylelint failure');
    const eslintError = new Error('eslint failure');
    execaCommand
      .mockRejectedValueOnce(styleError)
      .mockRejectedValueOnce(eslintError);

    await expect(createLintAction()({ format: true })).rejects.toMatchObject({
      errors: [styleError, eslintError],
      name: 'AggregateError',
    });
    expect(execaCommand.mock.calls.map(([command]) => command)).toEqual([
      'stylelint "**/*.{vue,css,less,scss}" --cache --fix',
      'eslint . --cache --fix',
      'prettier . --write --cache --log-level warn',
    ]);
  });

  it('completes when all formatters succeed', async () => {
    await expect(createLintAction()({ format: true })).resolves.toBeUndefined();
    expect(execaCommand).toHaveBeenCalledTimes(3);
  });

  it('checks Vue, CSS, Less and SCSS without fixing files', async () => {
    await expect(createLintAction()({})).resolves.toBeUndefined();
    expect(execaCommand.mock.calls.map(([command]) => command)).toEqual([
      'eslint . --cache',
      'prettier . --ignore-unknown --check --cache',
      'stylelint "**/*.{vue,css,less,scss}" --cache',
    ]);
  });
});
