-- 仅开发/测试用途：docker-compose.dev.yml 挂载，为集成测试创建独立数据库并授权应用账号。
CREATE DATABASE IF NOT EXISTS car_rental_test
  CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
GRANT ALL PRIVILEGES ON car_rental_test.* TO 'car_app'@'%';
FLUSH PRIVILEGES;
