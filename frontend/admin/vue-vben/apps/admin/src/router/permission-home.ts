/** M2-03: finance has self-service until the M5 finance APIs exist. */
export function adminPermissionHome(codes: string[]): string {
  return codes.includes('dashboard:view') ? '/analytics' : '/profile';
}
