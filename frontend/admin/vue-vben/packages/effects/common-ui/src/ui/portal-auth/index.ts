// 三个端共用的登录版式。单独走 `@vben/common-ui/auth` 子路径，不进包的总入口。
// The sign-in layout shared by the three portals, exported as `@vben/common-ui/auth`.
export { default as AuthCaptcha } from './auth-captcha.vue';
export { default as AuthHeading } from './auth-heading.vue';
export { default as AuthShell } from './auth-shell.vue';
export * from './branding';
export type { AuthPortal } from './types';
