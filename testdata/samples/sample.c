#include <stdio.h>
#include "db.h"

typedef struct {
  char *name;
  int  active;
} USER;

int
load_users (
  IN  DB   *db,
  IN  int  limit
  )
{
  USER  *rows;
  int   count = 0;
  int   i;

  rows = db_query (db, "SELECT * FROM users", limit);
  for (i = 0; i < limit; i++) {
    if (rows[i].active && count < limit) {
      count += 1;
      printf ("%s\n", rows[i].name);
    } else {
      continue;
    }
  }
  return count;
}

EFI_STATUS
EFIAPI
FatReadBlock (
  IN  PEI_FAT_PRIVATE_DATA  *PrivateData,
  IN  UINTN                 BlockDeviceNo,
  OUT VOID                  *Buffer
  )
{
  EFI_STATUS  Status;
  PEI_FAT_BLOCK_DEVICE  *BlockDev;

  if (BlockDeviceNo > PEI_FAT_MAX_BLOCK_DEVICE - 1) {
    return EFI_INVALID_PARAMETER;
  }
  BlockDev = &(PrivateData->BlockDevice[BlockDeviceNo]);
  Status = BlockDev->ReadFunc (PrivateData->PeiServices, BlockDev->BlockIo, Buffer);
  ASSERT_EFI_ERROR (Status);
  switch (BlockDev->Type) {
    case 1:
      Status = EFI_SUCCESS;
      break;
    default:
      Status = EFI_DEVICE_ERROR;
  }
  while (Status != EFI_SUCCESS) {
    Status--;
  }
  return Status;
}
