import { t } from "@/i18n";
import type { ClaudeDesktopModelStatus } from "@/types/webview";

export function claudeDesktopModelStatusLabel(
  model: ClaudeDesktopModelStatus,
): string | null {
  switch (model.reason) {
    case "sign_in_required":
      return t("需要登录");
    case "upgrade_required":
      return model.requiredPlan
        ? `${t("需要 ")}${model.requiredPlan[0]?.toUpperCase()}${model.requiredPlan.slice(1)}${t(" 套餐")}`
        : t("需要升级");
    case "verification_unavailable":
      return t("当前无法使用");
    case "model_not_installed":
      return t("未安装");
  }

  return null;
}
