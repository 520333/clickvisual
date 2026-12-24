import { Button, Space, Tooltip } from "antd";
import React from "react";
import { SelectLang, useModel } from "umi";
import Avatar from "./AvatarDropdown";
import styles from "./index.less";

export type SiderTheme = "light" | "dark";

function getV2Href() {
  return `${process.env.PUBLIC_PATH || "/"}v2/query`;
}

const RightContent: React.FC = () => {
  const { initialState } = useModel("@@initialState");

  if (!initialState || !initialState.settings) {
    return null;
  }

  const { navTheme, layout } = initialState.settings;
  let className = styles.right;

  if ((navTheme === "realDark" && layout === "top") || layout === "mix") {
    className = `${styles.right}  ${styles.dark}`;
  }

  return (
    <Space className={className}>
      <Avatar />
      <Tooltip placement="bottom" title={"切换到 v2"}>
        <Button type="link" href={getV2Href()}>
          v2
        </Button>
      </Tooltip>
      <SelectLang className={styles.action} reload={false} />
    </Space>
  );
};
export default RightContent;
