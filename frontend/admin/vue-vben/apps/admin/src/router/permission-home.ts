/** M2-07: only the safe overview or permitted self-service is a landing page. */
export function adminPermissionHome(codes: string[]): string {
  return codes.includes('cdn:overview:view') ? '/analytics' : '/profile';
}
