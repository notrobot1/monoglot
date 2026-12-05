#include <vector>
#include <iostream>
using namespace std;

struct User {
    std::string name;
    bool active;
};

class Repo {
public:
    int loadUsers(Db* db, int limit);
private:
    int total = 0;
};

int Repo::loadUsers(Db* db, int limit) {
    auto rows = db->query("SELECT * FROM users", limit);
    int count = 0;
    for (const auto& row : rows) {
        if (row.active && count < limit) {
            count += 1;
            std::cout << row.name << std::endl;
        } else {
            continue;
        }
    }
    return count;
}

template <typename T>
T twice(T x) { return x * 2; }

int main() {
    auto r = new Repo();
    auto f = [](int a) { return a + 1; };
    delete r;
    return 0;
}
