import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Descriptions,
  Empty,
  Layout,
  Space,
  Spin,
  Tag,
  Typography,
} from 'ant-design-vue';

export function registerGlobComp(app: App) {
  app
    .use(Alert)
    .use(Button)
    .use(Card)
    .use(ConfigProvider)
    .use(Descriptions)
    .use(Empty)
    .use(Layout)
    .use(Space)
    .use(Spin)
    .use(Tag)
    .use(Typography);
}
