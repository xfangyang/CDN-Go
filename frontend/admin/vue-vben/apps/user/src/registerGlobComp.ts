import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  Checkbox,
  Col,
  ConfigProvider,
  DatePicker,
  Descriptions,
  Empty,
  Layout,
  Popconfirm,
  Progress,
  Result,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'ant-design-vue';

export function registerGlobComp(app: App) {
  app
    .use(Alert)
    .use(Button)
    .use(Card)
    .use(Col)
    .use(DatePicker)
    .use(Progress)
    .use(Segmented)
    .use(Row)
    .use(Result)
    .use(Statistic)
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
