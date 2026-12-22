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
  Drawer,
  Empty,
  Input,
  InputNumber,
  Layout,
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
  Table,
  Tabs,
  Tag,
  Tooltip,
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
    .use(Input)
    .use(InputNumber)
    .use(Radio)
    .use(Tabs)
    .use(Layout)
    .use(Space)
    .use(Spin)
    .use(Tag)
    .use(Typography)
    .use(Drawer)
    .use(Tooltip);
}
