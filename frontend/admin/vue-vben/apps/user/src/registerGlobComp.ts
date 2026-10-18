import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  Checkbox,
  ConfigProvider,
  Descriptions,
  Empty,
  Layout,
  Popconfirm,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
} from 'ant-design-vue';

export function registerGlobComp(app: App) {
  app
    .use(Alert)
    .use(Button)
    .use(Card)
    .use(Checkbox)
    .use(Table)
    .use(Select)
    .use(Popconfirm)
    .use(ConfigProvider)
    .use(Descriptions)
    .use(Empty)
    .use(Layout)
    .use(Space)
    .use(Spin)
    .use(Tag)
    .use(Typography);
}
