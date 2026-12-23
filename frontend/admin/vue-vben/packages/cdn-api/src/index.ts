// 按服务导出生成契约，认证与传输实例由各应用持有。 / Applications own authentication and transport instances.
export * as admin from './generated/admin/admin/service/v1/index';
export * as cdnAdmin from './generated/admin/cdn/admin/service/v1/index';
export * as license from './generated/license/license/admin/service/v1/index';
export * as licenseClient from './generated/license/license/client/service/v1/index';
export * as user from './generated/user/cdn/user/service/v1/index';
export * from './package-change';
export * from './site-cc';
export * from './site-form';
export * from './site-list';
export * from './site-waf';
