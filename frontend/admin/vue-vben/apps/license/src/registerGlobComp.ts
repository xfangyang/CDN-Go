import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Descriptions,
  Divider,
  Empty,
  Form,
  Input,
  InputNumber,
  Layout,
  Modal,
  Popconfirm,
  QRCode,
  Select,
  Space,
  Spin,
  Statistic,
  Switch,
  Tag,
  Tooltip,
  Upload,
} from 'ant-design-vue';

export function registerGlobComp(app: App) {
  app
    .use(Alert)
    .use(Input)
    .use(InputNumber)
    .use(Select)
    .use(Switch)
    .use(Tag)
    .use(Popconfirm)
    .use(QRCode)
    .use(Descriptions)
    .use(Divider)
    .use(Tooltip)
    .use(Statistic)
    .use(Modal)
    .use(Form)
    .use(Button)
    .use(Card)
    .use(ConfigProvider)
    .use(Empty)
    .use(Layout)
    .use(Space)
    .use(Spin)
    .use(Upload);
}
