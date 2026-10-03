import type { AxiosRequestConfig, AxiosResponse } from 'axios';

import type { RequestClient } from '../request-client';

class FileUploader {
  private client: RequestClient;

  constructor(client: RequestClient) {
    this.client = client;
  }

  public async upload(
    url: string,
    data: { file: Blob | File } & Record<string, any>,
    config?: AxiosRequestConfig,
  ): Promise<AxiosResponse> {
    const formData = new FormData();

    Object.entries(data).forEach(([key, value]) => {
      formData.append(key, value);
    });

    // 注意：不要手动设置 Content-Type 为 'multipart/form-data'。
    // 浏览器在发送 FormData 时会自动生成带 boundary 的
    // 'multipart/form-data; boundary=----WebKitFormBoundaryXXX'，
    // 手动写死会导致 boundary 丢失，后端无法解析请求体。
    // null 会覆盖客户端默认的 JSON 请求头，且不会作为请求头发送。
    // 仅删除调用方的值会让 Axios 在合并配置时重新带入默认值。
    const headers: Record<string, any> = { ...config?.headers };
    for (const key of Object.keys(headers)) {
      if (key.toLowerCase() === 'content-type') {
        delete headers[key];
      }
    }
    headers['Content-Type'] = null;
    const finalConfig: AxiosRequestConfig = { ...config, headers };

    return this.client.post(url, formData, finalConfig);
  }
}

export { FileUploader };
