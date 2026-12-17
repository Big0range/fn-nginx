import type { GlobalThemeOverrides } from 'naive-ui'

/** 与原单文件页面保持一致的绿色主题 */
export const themeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#0d7a4e',
    primaryColorHover: '#0a6541',
    primaryColorPressed: '#075437',
    primaryColorSuppl: '#0d7a4e',
    successColor: '#17a365',
    errorColor: '#b42318',
    warningColor: '#a86400',
    borderRadius: '8px',
    borderRadiusSmall: '6px',
    fontSize: '14px',
    fontFamily:
      '-apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", sans-serif',
  },
  Button: {
    fontWeight: '560',
    fontSizeMedium: '13.5px',
    fontSizeSmall: '12.5px',
    fontSizeTiny: '12px',
    heightMedium: '36px',
    heightSmall: '32px',
    heightTiny: '26px',
    paddingMedium: '0 14px',
    paddingSmall: '0 12px',
    paddingTiny: '0 8px',
  },
  Input: {
    borderRadius: '8px',
    heightMedium: '36px',
    fontSizeMedium: '13px',
  },
  Modal: {
    borderRadius: '14px',
  },
  Tag: {
    borderRadius: '5px',
  },
  Tooltip: {
    borderRadius: '7px',
  },
}
