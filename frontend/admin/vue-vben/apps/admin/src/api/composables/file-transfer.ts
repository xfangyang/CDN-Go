import type { storageservicev1_UploadFileResponse } from '#/api/generated/admin/service/v1';

import { useMutation, type UseMutationOptions } from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { RequestClient } from '#/transport/rest';
import { resolveFileUrl } from '#/utils/file-url';

/**
 * 从本地存储下载文件
 * @param bucketName 文件桶名称
 * @param objectName 对象名称
 * @param preferPresignedUrl 是否优先使用预签名URL下载
 */
export async function downloadFile(
  bucketName: string,
  objectName: string,
  preferPresignedUrl: boolean,
) {
  if (preferPresignedUrl) {
    const resp = await apiClient.fileTransferService.DownloadFile({
      storageObject: { bucketName, objectName },
      preferPresignedUrl,
    });

    const url = resp.downloadUrl;
    if (!url) {
      throw new Error('The file download response is missing its signed URL');
    }

    const a = document.createElement('a');
    a.href = resolveFileUrl(url);
    a.target = '_blank';
    a.download = objectName || 'download';
    document.body.append(a);
    a.click();
    a.remove();
    return;
  }

  // The HTTP endpoint returns file bytes for direct downloads, not proto JSON.
  const blob = await RequestClient.getInstance().request<Blob>(
    'api/admin/v1/file/download',
    {
      method: 'GET',
      params: {
        'storageObject.bucketName': bucketName,
        'storageObject.objectName': objectName,
        preferPresignedUrl: false,
      },
      responseType: 'blob',
    },
  );
  if (!(blob instanceof Blob)) {
    throw new TypeError('The file download response is not a Blob');
  }
  const objectUrl = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = objectUrl;
  a.download = objectName || 'download';
  document.body.append(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(objectUrl);
}

/**
 * 上传文件到本地存储
 * @param bucketName 文件桶名称
 * @param fileDirectory 远端存储文件目录
 * @param fileData 文件数据
 * @param method 上传方法，支持 'post' 和 'put'
 * @param onUploadProgress 上传进度回调函数
 */
export async function uploadFile(
  bucketName: string,
  fileDirectory: string,
  fileData: File,
  method: 'post' | 'put' = 'post',
  onUploadProgress?: (progressEvent: any) => void,
) {
  // kratos 未注册 form-data codec，multipart 上传是死路径（后端 400
  // unregister Content-Type，go 参照后端同型）。JSON 形态（bytes 走 base64）
  // 才是生成客户端定义的活路；手工组 protojson 同形请求体以保留
  // axios 的 onUploadProgress（生成客户端的 transport.unary 不支持上传进度）。
  // 响应经 ResponseData 拦截器解包，直接是 UploadFileResponse（含 publicUrl）。
  const file = await fileToBase64(fileData);
  const body = {
    file,
    mime: fileData.type,
    size: String(fileData.size),
    sourceFileName: fileData.name,
    storageObject: { bucketName, fileDirectory },
  };
  const response =
    await RequestClient.getInstance().request<storageservicev1_UploadFileResponse>(
      'api/admin/v1/file/upload',
      {
        method: method === 'put' ? 'PUT' : 'POST',
        data: body,
        onUploadProgress,
      },
    );
  if (!response?.publicUrl) {
    throw new Error('The file upload response is missing its public URL');
  }
  return { ...response, publicUrl: resolveFileUrl(response.publicUrl) };
}

function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener('error', () =>
      reject(reader.error ?? new Error('文件读取失败')),
    );
    reader.addEventListener('load', () => {
      const dataUrl = String(reader.result ?? '');
      const idx = dataUrl.indexOf('base64,');
      if (idx === -1) {
        reject(new Error('The file reader did not return base64 content'));
        return;
      }
      resolve(dataUrl.slice(idx + 'base64,'.length));
    });
    reader.readAsDataURL(file);
  });
}

// -----------------------------------------------------------------------------
// 下载文件 Hook
// -----------------------------------------------------------------------------
export function useDownloadFile(
  options?: UseMutationOptions<
    void,
    Error,
    {
      bucketName: string;
      objectName: string;
      preferPresignedUrl?: boolean;
    }
  >,
) {
  return useMutation({
    mutationFn: async ({
      bucketName,
      objectName,
      preferPresignedUrl = false,
    }) => {
      return downloadFile(bucketName, objectName, preferPresignedUrl);
    },
    ...options,
  });
}

// -----------------------------------------------------------------------------
// 上传文件 Hook（支持进度）
// -----------------------------------------------------------------------------
export function useUploadFile(
  options?: UseMutationOptions<
    storageservicev1_UploadFileResponse,
    Error,
    {
      bucketName: string;
      file: File;
      fileDirectory: string;
      method?: 'post' | 'put';
      onUploadProgress?: (progressEvent: any) => void;
    }
  >,
) {
  return useMutation({
    mutationFn: async ({
      bucketName,
      fileDirectory,
      file,
      method = 'post',
      onUploadProgress,
    }) => {
      return uploadFile(
        bucketName,
        fileDirectory,
        file,
        method,
        onUploadProgress,
      );
    },
    ...options,
  });
}
