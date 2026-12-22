/** 本应用自绘的线条图标（24×24），离线可用。 / Offline line icons. */
export const iconPaths = {
  bolt: 'M13 2L4 14h7l-1 8 9-12h-7z',
  box: 'M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9',
  cart: 'M3 4h2l2.5 11h10L20 7H6M9 20h.01M17 20h.01',
  file: 'M6 3h8l5 5v13H6zM14 3v5h5M9 13h7M9 17h7',
  gear: 'M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM12 2v3m0 14v3M2 12h3m14 0h3M5 5l2 2m10 10l2 2M19 5l-2 2M7 17l-2 2',
  globe:
    'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18',
  home: 'M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z',
  key: 'M7.5 16a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9zM12 11.5h10M18.5 11.5V16M22 11.5V15',
  pulse: 'M3 12h4l2-7 4 14 2-7h6',
  server: 'M4 4h16v7H4zM4 13h16v7H4zM8 7.5h.01M8 16.5h.01',
  shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6zM9 12l2 2 4-4',
  up: 'M12 16V4m0 0l-5 5m5-5l5 5M4 20h16',
  users:
    'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zm-7 9a7 7 0 0 1 14 0M17 4a4 4 0 0 1 0 7m5 9a7 7 0 0 0-4-6',
  wallet: 'M3 7h16a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H3zM3 7l12-3v3M17 13.5h.01',
} as const;

export type IconName = keyof typeof iconPaths;
