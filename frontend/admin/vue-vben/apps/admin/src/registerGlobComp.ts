import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  Col,
  DatePicker,
  Descriptions,
  Divider,
  Drawer,
  Dropdown,
  Empty,
  Form,
  Input,
  InputNumber,
  Layout,
  Menu,
  Modal,
  Popconfirm,
  Progress,
  Radio,
  Result,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Tree,
  Typography,
  Upload,
} from 'ant-design-vue';

/**
 * 注册全局组件
 *
 * 注意保持完整：页面模板直接使用 `<a-xxx>` kebab 标签（vben 不做 antd
 * 自动按需注册），漏注册的组件会被 Vue 当成未知元素——不报错但整块
 * 不渲染或以裸 HTML 内联泄漏（曾导致通知渠道/服务监控页面破版）。
 * @param app
 */
export function registerGlobComp(app: App) {
  app
    .use(Input)
    .use(Button)
    .use(Layout)
    .use(Space)
    .use(Card)
    .use(Col)
    .use(DatePicker)
    .use(Progress)
    .use(Segmented)
    .use(Row)
    .use(Result)
    .use(Statistic)
    .use(Switch)
    .use(Popconfirm)
    .use(Dropdown)
    .use(Drawer)
    .use(Empty)
    .use(Spin)
    .use(Tag)
    .use(Typography)
    .use(Tabs)
    .use(Divider)
    .use(Menu)
    .use(Select)
    .use(Tree)
    .use(Form)
    .use(InputNumber)
    .use(Modal)
    .use(Tooltip)
    .use(Alert)
    .use(Descriptions)
    .use(Table)
    // Radio 的 install 同时注册 ARadio / ARadioGroup / ARadioButton
    .use(Radio)
    // Upload 的 install 同时注册 AUpload 与 AUploadDragger（Excel 导入弹窗用 a-upload-dragger）
    .use(Upload);
}
