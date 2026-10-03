import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Empty,
  Layout,
  Space,
  Spin,
} from 'ant-design-vue';

export function registerGlobComp(app: App) {
  app
    .use(Alert)
    .use(Button)
    .use(Card)
    .use(ConfigProvider)
    .use(Empty)
    .use(Layout)
    .use(Space)
    .use(Spin);
}
