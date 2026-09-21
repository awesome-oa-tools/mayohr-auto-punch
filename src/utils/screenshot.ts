import { S3Client, PutObjectCommand } from "@aws-sdk/client-s3";
import { Page } from "puppeteer";
import { mkdirSync, writeFileSync } from "fs";
import { join, resolve } from "path";
import { logger } from "./logger";

const s3Client = new S3Client({ region: process.env.AWS_REGION });

export async function captureAndUploadScreenshot(
  page: Page,
  step: string
): Promise<string | null> {
  const bucket = process.env.SCREENSHOT_S3_BUCKET;
  if (!bucket) {
    // 本地執行沒有 bucket，改存到磁碟方便除錯
    return captureToDisk(page, step);
  }

  try {
    const screenshot = await page.screenshot({ fullPage: true });
    const timestamp = new Date().toISOString().replace(/[:.]/g, "-");
    const key = `screenshots/${timestamp}_${step}.png`;

    await s3Client.send(
      new PutObjectCommand({
        Bucket: bucket,
        Key: key,
        Body: screenshot,
        ContentType: "image/png",
      })
    );

    const url = `s3://${bucket}/${key}`;
    logger.info(`截圖已上傳: ${url}`);
    return url;
  } catch (error) {
    logger.error(
      "截圖上傳失敗:",
      error instanceof Error ? error.message : String(error)
    );
    return null;
  }
}

async function captureToDisk(page: Page, step: string): Promise<string | null> {
  const dir = resolve(process.env.SCREENSHOT_DIR || "screenshots");

  try {
    const screenshot = await page.screenshot({ fullPage: true });
    const timestamp = new Date().toISOString().replace(/[:.]/g, "-");
    const file = join(dir, `${timestamp}_${step}.png`);

    mkdirSync(dir, { recursive: true });
    writeFileSync(file, screenshot);

    logger.info(`截圖已儲存: ${file}`);
    return file;
  } catch (error) {
    logger.error(
      "截圖儲存失敗:",
      error instanceof Error ? error.message : String(error)
    );
    return null;
  }
}
