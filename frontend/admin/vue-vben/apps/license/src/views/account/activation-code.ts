// 授权中心只接受连写或每 4 位一组（6 组）的激活码，分组显示须用同一种写法。
// The license center accepts the code bare or as six groups of four, so show it that way.
export const groupActivationCode = (code: string) =>
  code.match(/.{1,4}/g)?.join('-') ?? '';
