#!/bin/bash
source ./lib.sh

load_users() {
  local db=$1
  local limit=$2
  rows=$(db_query "SELECT * FROM users" "$limit")
  count=0
  for row in $rows; do
    if [ "$row" != "" ] && [ $count -lt $limit ]; then
      count=$((count + 1))
      echo "$row"
    else
      continue
    fi
  done
  return $count
}
