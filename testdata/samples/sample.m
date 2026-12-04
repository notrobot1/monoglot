#import <Foundation/Foundation.h>

@interface Repo : NSObject
- (int)loadUsers:(Db *)db limit:(int)limit;
@end

@implementation Repo
- (int)loadUsers:(Db *)db limit:(int)limit {
    NSArray *rows = [db query:@"SELECT * FROM users" limit:limit];
    int count = 0;
    for (User *row in rows) {
        if (row.active && count < limit) {
            count += 1;
            NSLog(@"%@", row.name);
        } else {
            continue;
        }
    }
    return count;
}
@end

int helper(int a, int b) {
    return add(a, b);
}
